# telemetry

## Overview

Go module that connects `golang.org/x/exp/event` to common backends: logs to `log/slog`, metrics to OpenTelemetry or Prometheus. It also has small OpenTelemetry helpers for HTTP servers, HTTP clients and databases. See [README.md](./README.md) for usage.

## Interface

- `MultiHandler` forwards events to its `Log`, `Metric` and `Trace` handlers, in that order; `Close` closes them. [telemetry.go:MultiHandler] [telemetry.go:MultiHandler.Event] [telemetry.go:MultiHandler.Close]
- `NewSlogHandler(logger, opts...)` writes log events to slog. [slog.go:NewSlogHandler] [slog.go:SlogHandler.Event]
- `NewMetricHandler(meter, opts...)` records metric events in OpenTelemetry. [metric.go:NewMetricHandler] [metric.go:MetricHandler.Event]
- `NewPrometheusHandler(registerer, opts...)` records metric events in Prometheus; `Collector(name)` looks one up. [prometheus.go:NewPrometheusHandler] [prometheus.go:PrometheusHandler.Event] [prometheus.go:PrometheusHandler.Collector]
- Error handler options: `WithSlogErrorHandler`, `WithErrorHandler` and `WithPrometheusErrorHandler`. [slog.go:WithSlogErrorHandler] [metric.go:WithErrorHandler] [prometheus.go:WithPrometheusErrorHandler]
- `NewTracer(ctx, cfg)` sets up OTLP/HTTP tracing and returns a shutdown function. [tracer.go:NewTracer] [tracer.go:TracerConfig]
- `HTTPHandler`, `NewHTTPClient` and `NewDB` add tracing to servers, clients and Postgres. [tracer.go:HTTPHandler] [tracer.go:NewHTTPClient] [tracer.go:NewDB]
- `SlogAttrsFromSpanContext` appends `trace_id` and `span_id`. [logger.go:SlogAttrsFromSpanContext]

## Invariants

- Constructors reject a nil logger, meter or registerer with an error. [slog.go:ErrNilLogger] [metric.go:ErrNilMeter] [prometheus.go:ErrNilRegisterer]
- Bad events do not panic. They go to the error handler, or to `log.Printf` by default, and are dropped. A label that OpenTelemetry cannot hold, such as a `uint64`, is left out without an error, and the metric is still recorded. [metric.go:labelToAttribute] [metric.go:MetricHandler.handleError] [prometheus.go:PrometheusHandler.handleError] [slog.go:SlogHandler.handleError]
- The slog handler processes only log events; the metric handlers process only metric events. [slog.go:SlogHandler.Event] [metric.go:MetricHandler.Event] [prometheus.go:PrometheusHandler.Event]
- A label named `error` raises a log event to the Error level. [slog.go:SlogHandler.Event]
- In Prometheus, a metric's label names are fixed by its first event. Reusing a name with another type or namespace gives `ErrMetricConflict`. [prometheus.go:PrometheusHandler] [prometheus.go:PrometheusHandler.collector] [prometheus.go:ErrMetricConflict]
- Counter values and durations must not be negative. [metric.go:MetricHandler.newRecordFunc] [prometheus.go:record]
- `HTTPHandler` does not trace `/health`. [tracer.go:HTTPHandler]
- `NewDB` opens the driver named `postgres`, which the caller must import. [tracer.go:NewDB]

## Side Effects

- `NewTracer` replaces the global tracer provider and propagator, and exports spans over the network. It uses plain HTTP unless the `OTEL_EXPORTER_OTLP_*` variables configure the transport, for example with an `https://` endpoint. Call the returned shutdown function. [tracer.go:initHTTPTracerProvider] [tracer.go:otlpTransportFromEnv]
- The Prometheus handler registers collectors on first use. `Close` unregisters only those it registered. [prometheus.go:PrometheusHandler.register] [prometheus.go:PrometheusHandler.Close]
- The slog handler writes log records, and marks the current span as failed for error events. [slog.go:SlogHandler.Event] [slog.go:SlogHandler.logAttrs]

## Verification

- Run: `go test ./...` from `telemetry/`
