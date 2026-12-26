// Package server provides production-ready HTTP server utilities with graceful shutdown.
//
// This package simplifies the creation of HTTP servers with sensible defaults
// for production use, including proper timeouts, graceful shutdown handling,
// and signal management.
//
// Key features:
// - Sensible timeout defaults for production use
// - Graceful shutdown on SIGINT/SIGTERM signals
// - Proper error handling and logging
// - Support for running multiple servers concurrently
//
// Example usage:
//
//	// Simple server with default settings
//	server.ListenAndServe(":8080", myHandler)
//
//	// Multiple servers with custom configuration
//	cfg := server.Config{WriteTimeout: 30 * time.Second}
//	server1 := cfg.New(":8080", apiHandler)
//	server2 := server.New(":8081", adminHandler)
//	cfg.WaitGroup(server1, server2)
//
// The servers will automatically handle SIGINT (Ctrl+C) and SIGTERM signals
// for graceful shutdown, allowing in-flight requests to complete before
// terminating the process.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// MB represents 1 megabyte in bytes
const MB = 1 << 20

// ListenAndServe runs New(port, handler) with WaitGroup: it blocks until
// SIGINT/SIGTERM or a listen failure, then shuts down gracefully. It returns
// the listen error, if any.
//
// Example:
//
//	if err := server.ListenAndServe(":8080", myHandler); err != nil {
//		log.Fatal(err)
//	}
func ListenAndServe(port string, handler http.Handler) error {
	return Config{}.ListenAndServe(port, handler)
}

// New creates a new HTTP server with production-ready default settings.
//
// The server is configured with appropriate timeouts for production use:
// - Read timeout: 5 seconds
// - Write timeout: 5 seconds
// - Read header timeout: 5 seconds
//
// These defaults help prevent resource exhaustion and provide good performance
// characteristics for most HTTP services.
//
// Parameters:
//   - port: The port to listen on (e.g., ":8080", "localhost:3000")
//   - handler: The HTTP handler to serve requests
//
// Returns:
//   - A configured *http.Server ready to start
//
// Example:
//
//	server := server.New(":8080", myHandler)
//	log.Fatal(server.ListenAndServe())
//
// Use Config to change the timeouts. To limit handler time or body size, wrap
// handler with http.TimeoutHandler (not for streaming) or http.MaxBytesHandler.
func New(port string, handler http.Handler) *http.Server {
	return Config{}.New(port, handler)
}

// WaitGroup runs servers concurrently until SIGINT or SIGTERM is received, or
// until any server fails to listen, and then shuts all of them down,
// allowing in-flight requests up to 5 seconds to finish (use Config.WaitGroup
// to change that). It returns the listen errors, joined (nil after a clean
// signal-driven shutdown).
//
// Unless a server already sets BaseContext, request contexts are derived from
// a context that is canceled only after the shutdown grace period, so
// in-flight requests are not canceled the moment the signal arrives.
//
// Example:
//
//	err := server.WaitGroup(
//		server.New(":8080", apiHandler),
//		server.New(":9090", metricsHandler),
//	)
func WaitGroup(servers ...*http.Server) error {
	return Config{}.WaitGroup(servers...)
}

// WaitGroup is like the package-level WaitGroup, but in-flight requests get
// c.ShutdownTimeout to finish. The other fields of c are not applied to
// servers; create them with c.New for that.
func (c Config) WaitGroup(servers ...*http.Server) error {
	// SIGINT: Ctrl+C (os.Interrupt is the portable name).
	// SIGTERM: sent by Kubernetes and most process managers on shutdown.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	baseCtx, cancelBase := context.WithCancel(context.Background())
	defer cancelBase()

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	// Any listen failure triggers shutdown of the other servers.
	ctx, fail := context.WithCancel(ctx)
	defer fail()

	for _, srv := range servers {
		if srv.BaseContext == nil {
			srv.BaseContext = func(net.Listener) context.Context { return baseCtx }
		}

		wg.Go(func() {
			slog.Default().Info("Server starting", slog.String("addr", srv.Addr))
			err := srv.ListenAndServe()
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				slog.Default().Error("Error starting server",
					slog.String("err", err.Error()),
					slog.String("addr", srv.Addr))
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
				fail()
				return
			}
			slog.Default().Info("Server stopped", slog.String("addr", srv.Addr))
		})
	}

	<-ctx.Done()

	// Restore default signal behaviour: a second Ctrl+C kills the process.
	stop()

	shutdownCtx, cancel := c.shutdownContext()
	defer cancel()

	var shutdown sync.WaitGroup
	for _, srv := range servers {
		shutdown.Go(func() {
			if err := srv.Shutdown(shutdownCtx); err != nil {
				slog.Default().Warn("Error shutting down server",
					slog.String("err", err.Error()),
					slog.String("addr", srv.Addr))
			}
		})
	}
	shutdown.Wait()

	// Cancel the requests that outlived the grace period.
	cancelBase()
	wg.Wait()

	return errors.Join(errs...)
}
