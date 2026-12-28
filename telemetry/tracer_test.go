package telemetry

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestNewTracer(t *testing.T) {
	prev := otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTracerProvider(prev) })

	shutdown, err := NewTracer(t.Context(), TracerConfig{ServiceName: "test", SampleRate: 1})
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	assert.NoError(t, shutdown(ctx))
}

func TestHTTPHandlerSpanNames(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { otel.SetTracerProvider(prev) })

	mux := http.NewServeMux()
	mux.HandleFunc("GET /users/{id}", func(w http.ResponseWriter, r *http.Request) {})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {})
	srv := HTTPHandler(mux)

	for _, path := range []string{"/users/1", "/missing", "/health"} {
		srv.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	var names []string
	for _, s := range sr.Ended() {
		names = append(names, s.Name())
	}
	assert.Equal(t, []string{"GET /users/{id}", "GET"}, names)
}

func TestNewTransportKeepsDefaults(t *testing.T) {
	tr := newTransport()
	assert.NotNil(t, tr.Proxy, "proxy from environment")
	assert.NotNil(t, tr.DialContext)
	assert.NotZero(t, tr.TLSHandshakeTimeout)
	assert.True(t, tr.ForceAttemptHTTP2)
	assert.Equal(t, 10, tr.MaxIdleConnsPerHost)
}

func TestNewTracerTLS(t *testing.T) {
	// firstByte returns the first byte the exporter sends to a listener.
	firstByte := func(t *testing.T, env map[string]string) byte {
		t.Helper()
		for _, name := range otlpTransportEnv {
			t.Setenv(name, "")
		}
		l, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { l.Close() })
		for name, value := range env {
			t.Setenv(name, strings.ReplaceAll(value, "ADDR", l.Addr().String()))
		}
		first := make(chan byte, 1)
		go func() {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			b := make([]byte, 1)
			if _, err := io.ReadFull(conn, b); err == nil {
				first <- b[0]
			}
		}()

		prev := otel.GetTracerProvider()
		t.Cleanup(func() { otel.SetTracerProvider(prev) })
		shutdown, err := NewTracer(t.Context(), TracerConfig{ServiceName: "test", SampleRate: 1})
		require.NoError(t, err)
		_, span := otel.Tracer("test").Start(t.Context(), "span")
		span.End()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		_ = shutdown(ctx) // The listener never answers, so the export fails.

		select {
		case b := <-first:
			return b
		case <-time.After(2 * time.Second):
			t.Fatal("nothing was exported")
			return 0
		}
	}

	const tlsHandshake = 0x16
	tests := map[string]struct {
		env  map[string]string
		want byte
	}{
		"https endpoint":        {map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "https://ADDR"}, tlsHandshake},
		"https traces endpoint": {map[string]string{"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT": "https://ADDR/v1/traces"}, tlsHandshake},
		"http endpoint":         {map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "http://ADDR"}, 'P'},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.want, firstByte(t, tt.env))
		})
	}
}

func TestOTLPTransportFromEnv(t *testing.T) {
	for _, name := range otlpTransportEnv {
		t.Setenv(name, "")
	}
	assert.False(t, otlpTransportFromEnv(), "plain HTTP stays the default")
	t.Setenv("OTEL_EXPORTER_OTLP_INSECURE", "false")
	assert.True(t, otlpTransportFromEnv())
}
