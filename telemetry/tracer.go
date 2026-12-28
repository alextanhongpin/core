package telemetry

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/uptrace/opentelemetry-go-extra/otelsql"
	"go.opentelemetry.io/contrib/instrumentation/net/http/httptrace/otelhttptrace"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	"go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
)

type TracerConfig struct {
	ServiceName    string
	ServiceVersion string
	Environment    string
	SampleRate     float64
}

// NewHTTPClient returns a client with a 30-second timeout whose requests are
// traced and propagate the trace context.
func NewHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: otelhttp.NewTransport(
			newTransport(),
			otelhttp.WithClientTrace(func(ctx context.Context) *httptrace.ClientTrace {
				return otelhttptrace.NewClientTrace(ctx)
			}),
		),
	}
}

// newTransport clones http.DefaultTransport so that proxy settings and dial,
// TLS handshake and HTTP/2 defaults are kept.
func newTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns = 100
	t.MaxIdleConnsPerHost = 10
	t.IdleConnTimeout = 90 * time.Second
	return t
}

// HTTPHandler traces requests to next, except /health. Spans are named
// "METHOD PATTERN" once an http.ServeMux inside next has matched a route,
// and "METHOD" otherwise.
func HTTPHandler(next http.Handler) http.Handler {
	return otelhttp.NewHandler(
		next,
		"http-server",
		otelhttp.WithMessageEvents(otelhttp.ReadEvents, otelhttp.WriteEvents),
		otelhttp.WithFilter(func(req *http.Request) bool {
			return req.URL.Path != "/health"
		}),
	)
}

// NewTracer installs a global tracer provider that exports spans over
// OTLP/HTTP, and returns its shutdown function. By default it sends plain HTTP
// to localhost:4318. The OTEL_EXPORTER_OTLP_* variables change that: an https
// endpoint uses TLS.
func NewTracer(ctx context.Context, cfg TracerConfig) (func(context.Context) error, error) {
	res, err := resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName(cfg.ServiceName),
			semconv.ServiceVersion(cfg.ServiceVersion),
			semconv.DeploymentEnvironmentNameKey.String(cfg.Environment),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("merging resource: %w", err)
	}

	// https://opentelemetry.io/docs/languages/sdk-configuration/otlp-exporter/
	shutdown, err := initHTTPTracerProvider(ctx, res, cfg)
	if err != nil {
		return nil, err
	}

	return shutdown, nil
}

// otlpTransportEnv lists the variables from which the exporter decides whether
// to use TLS.
var otlpTransportEnv = []string{
	"OTEL_EXPORTER_OTLP_ENDPOINT",
	"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT",
	"OTEL_EXPORTER_OTLP_INSECURE",
	"OTEL_EXPORTER_OTLP_TRACES_INSECURE",
	"OTEL_EXPORTER_OTLP_CERTIFICATE",
	"OTEL_EXPORTER_OTLP_TRACES_CERTIFICATE",
	"OTEL_EXPORTER_OTLP_CLIENT_CERTIFICATE",
	"OTEL_EXPORTER_OTLP_TRACES_CLIENT_CERTIFICATE",
}

// otlpTransportFromEnv reports whether the environment configures the exporter's
// transport. WithInsecure must not be used then, because it would override it.
func otlpTransportFromEnv() bool {
	return slices.ContainsFunc(otlpTransportEnv, func(name string) bool {
		return strings.TrimSpace(os.Getenv(name)) != ""
	})
}

func initHTTPTracerProvider(ctx context.Context, res *resource.Resource, cfg TracerConfig) (func(context.Context) error, error) {
	var opts []otlptracehttp.Option
	if !otlpTransportFromEnv() {
		opts = append(opts, otlptracehttp.WithInsecure())
	}
	exporter, err := otlptracehttp.New(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("creating otlptracehttp: %w", err)
	}

	sampler := trace.ParentBased(
		trace.TraceIDRatioBased(cfg.SampleRate),
	)

	tp := trace.NewTracerProvider(
		trace.WithBatcher(exporter,
			trace.WithMaxQueueSize(2048),
			trace.WithMaxExportBatchSize(512),
			trace.WithBatchTimeout(5*time.Second),
		),
		trace.WithResource(res),
		trace.WithSampler(sampler),
	)

	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return tp.Shutdown, nil
}

func NewDB(dsn string) (*sql.DB, error) {
	return otelsql.Open("postgres", dsn,
		otelsql.WithAttributes(semconv.DBSystemNamePostgreSQL),
	)
}
