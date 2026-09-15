package tracer

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.24.0"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

// Config defines settings for OpenTelemetry tracer initialization.
type Config struct {
	ServiceName string
	Environment string
	Endpoint    string
	Enabled     bool
	UseStdout   bool
	Writer      io.Writer
}

var (
	globalMu       sync.RWMutex
	globalProvider *sdktrace.TracerProvider
)

// InitTracer initializes the OpenTelemetry TracerProvider according to Config.
// If Enabled is false, it returns an inactive no-op tracer with zero runtime overhead (Rule 9).
func InitTracer(ctx context.Context, cfg Config) (*sdktrace.TracerProvider, func(context.Context) error, error) {
	if cfg.ServiceName == "" {
		cfg.ServiceName = "grove-platform"
	}
	if cfg.Environment == "" {
		cfg.Environment = "dev"
	}

	// Environment variable overrides
	if envVal := os.Getenv("GROVE_TRACER_ENABLED"); envVal != "" {
		cfg.Enabled = strings.ToLower(envVal) == "true" || envVal == "1"
	}
	if envVal := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"); envVal != "" && cfg.Endpoint == "" {
		cfg.Endpoint = envVal
	}

	if !cfg.Enabled {
		// No-op tracer provider when tracing is disabled (Rule 9)
		noopProvider := noop.NewTracerProvider()
		otel.SetTracerProvider(noopProvider)
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
			propagation.TraceContext{},
			propagation.Baggage{},
		))

		return nil, func(context.Context) error { return nil }, nil
	}

	// Build resource attributes
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceNameKey.String(cfg.ServiceName),
			semconv.DeploymentEnvironmentKey.String(cfg.Environment),
		),
		resource.WithProcess(),
		resource.WithOS(),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create otel resource: %w", err)
	}

	var spanProcessor sdktrace.SpanProcessor
	if cfg.Endpoint != "" {
		endpoint := cfg.Endpoint
		endpoint = strings.TrimPrefix(endpoint, "http://")
		endpoint = strings.TrimPrefix(endpoint, "https://")

		exporter, expErr := otlptracegrpc.New(ctx,
			otlptracegrpc.WithInsecure(),
			otlptracegrpc.WithEndpoint(endpoint),
		)
		if expErr != nil {
			return nil, nil, fmt.Errorf("failed to create otlp grpc trace exporter: %w", expErr)
		}
		spanProcessor = sdktrace.NewBatchSpanProcessor(exporter)
	} else if cfg.UseStdout || cfg.Writer != nil {
		var w io.Writer = os.Stdout
		if cfg.Writer != nil {
			w = cfg.Writer
		}
		exporter, expErr := stdouttrace.New(
			stdouttrace.WithWriter(w),
			stdouttrace.WithoutTimestamps(),
		)
		if expErr != nil {
			return nil, nil, fmt.Errorf("failed to create stdout trace exporter: %w", expErr)
		}
		spanProcessor = sdktrace.NewSimpleSpanProcessor(exporter)
	} else {
		// Default when enabled without specific endpoint or stdout: try localhost:4317
		endpoint := "localhost:4317"
		exporter, expErr := otlptracegrpc.New(ctx,
			otlptracegrpc.WithInsecure(),
			otlptracegrpc.WithEndpoint(endpoint),
		)
		if expErr != nil {
			stdoutExp, _ := stdouttrace.New(stdouttrace.WithWriter(io.Discard))
			spanProcessor = sdktrace.NewSimpleSpanProcessor(stdoutExp)
		} else {
			spanProcessor = sdktrace.NewBatchSpanProcessor(exporter)
		}
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
		sdktrace.WithResource(res),
		sdktrace.WithSpanProcessor(spanProcessor),
	)

	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	globalMu.Lock()
	globalProvider = tp
	globalMu.Unlock()

	shutdown := func(shutdownCtx context.Context) error {
		globalMu.Lock()
		defer globalMu.Unlock()
		if tp != nil {
			return tp.Shutdown(shutdownCtx)
		}
		return nil
	}

	return tp, shutdown, nil
}

// Tracer returns a named tracer from the global OpenTelemetry provider.
func Tracer(name string) trace.Tracer {
	return otel.GetTracerProvider().Tracer(name)
}

// StartSpan begins a new trace span linked to ctx.
func StartSpan(ctx context.Context, tracerName, spanName string, opts ...trace.SpanStartOption) (context.Context, trace.Span) {
	return Tracer(tracerName).Start(ctx, spanName, opts...)
}

// TraceIDFromContext extracts the hex-encoded trace ID from the context if available.
func TraceIDFromContext(ctx context.Context) string {
	span := trace.SpanFromContext(ctx)
	if span != nil && span.SpanContext().IsValid() {
		return span.SpanContext().TraceID().String()
	}
	return ""
}

// SpanFromContext returns the current OpenTelemetry span from context.
func SpanFromContext(ctx context.Context) trace.Span {
	return trace.SpanFromContext(ctx)
}

// SpanIDFromContext extracts the hex-encoded span ID from the context if available.
func SpanIDFromContext(ctx context.Context) string {
	span := trace.SpanFromContext(ctx)
	if span != nil && span.SpanContext().IsValid() {
		return span.SpanContext().SpanID().String()
	}
	return ""
}
