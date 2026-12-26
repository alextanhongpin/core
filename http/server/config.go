package server

import (
	"context"
	"net/http"
	"time"
)

// Config sets the timeouts of a server. A zero field takes the value from
// DefaultConfig and a negative field disables that timeout, so Config{}
// behaves like the package-level functions.
//
//	cfg := server.Config{WriteTimeout: 30 * time.Second, ShutdownTimeout: 20 * time.Second}
//	err := cfg.ListenAndServe(":8080", handler)
type Config struct {
	// ReadHeaderTimeout bounds reading the request headers. Default 5s.
	ReadHeaderTimeout time.Duration

	// ReadTimeout bounds reading the whole request, including the body.
	// Default 5s.
	ReadTimeout time.Duration

	// WriteTimeout bounds the time from the end of the request headers to the
	// end of the response. It does not cancel the request context, so keep
	// handler deadlines (such as http.TimeoutHandler) below it. Disable it for
	// server-sent events. Default 5s.
	WriteTimeout time.Duration

	// IdleTimeout bounds the wait for the next request on a keep-alive
	// connection. Behind a load balancer, make it longer than the load
	// balancer's own idle timeout. Default: ReadTimeout.
	IdleTimeout time.Duration

	// ShutdownTimeout is how long in-flight requests may take to finish after
	// a shutdown signal. Keep it below the time your orchestrator waits before
	// killing the process. Default 5s.
	ShutdownTimeout time.Duration
}

// DefaultConfig returns the values used for zero fields of Config. IdleTimeout
// is zero, which net/http treats as ReadTimeout.
func DefaultConfig() Config {
	return Config{
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		ShutdownTimeout:   5 * time.Second,
	}
}

// WithDefaults returns a copy of c with zero fields replaced by the values
// from DefaultConfig.
func (c Config) WithDefaults() Config {
	d := DefaultConfig()
	if c.ReadHeaderTimeout == 0 {
		c.ReadHeaderTimeout = d.ReadHeaderTimeout
	}
	if c.ReadTimeout == 0 {
		c.ReadTimeout = d.ReadTimeout
	}
	if c.WriteTimeout == 0 {
		c.WriteTimeout = d.WriteTimeout
	}
	if c.ShutdownTimeout == 0 {
		c.ShutdownTimeout = d.ShutdownTimeout
	}
	return c
}

// New is like the package-level New with the timeouts of c. ShutdownTimeout is
// not part of http.Server: run the server with c.WaitGroup to apply it.
func (c Config) New(port string, handler http.Handler) *http.Server {
	c = c.WithDefaults()
	return &http.Server{
		Addr:              port,
		ReadHeaderTimeout: c.ReadHeaderTimeout,
		ReadTimeout:       c.ReadTimeout,
		WriteTimeout:      c.WriteTimeout,
		IdleTimeout:       c.IdleTimeout,
		Handler:           handler,
	}
}

// ListenAndServe is like the package-level ListenAndServe with the timeouts
// of c.
func (c Config) ListenAndServe(port string, handler http.Handler) error {
	return c.WaitGroup(c.New(port, handler))
}

// shutdownContext returns a context that ends after ShutdownTimeout.
func (c Config) shutdownContext() (context.Context, context.CancelFunc) {
	timeout := c.WithDefaults().ShutdownTimeout
	if timeout < 0 {
		return context.WithCancel(context.Background())
	}
	return context.WithTimeout(context.Background(), timeout)
}
