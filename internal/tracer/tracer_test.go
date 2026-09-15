package tracer

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
)

func TestInitTracer_Disabled(t *testing.T) {
	ctx := context.Background()
	tp, shutdown, err := InitTracer(ctx, Config{
		ServiceName: "grove-test-disabled",
		Enabled:     false,
	})
	if err != nil {
		t.Fatalf("unexpected error when disabled: %v", err)
	}
	if tp != nil {
		t.Fatal("expected nil TracerProvider when disabled, got instance")
	}

	spanCtx, span := StartSpan(ctx, "test-tracer", "noop-span")
	defer span.End()

	traceID := TraceIDFromContext(spanCtx)
	if traceID != "" {
		t.Fatalf("expected empty traceID for no-op tracer, got %s", traceID)
	}

	if err := shutdown(ctx); err != nil {
		t.Fatalf("unexpected shutdown error: %v", err)
	}
}

func TestInitTracer_Enabled(t *testing.T) {
	ctx := context.Background()
	var buf bytes.Buffer

	tp, shutdown, err := InitTracer(ctx, Config{
		ServiceName: "grove-test-service",
		Environment: "test",
		Enabled:     true,
		UseStdout:   true,
		Writer:      &buf,
	})
	if err != nil {
		t.Fatalf("failed to init enabled tracer: %v", err)
	}
	if tp == nil {
		t.Fatal("expected non-nil TracerProvider when enabled")
	}
	defer func() {
		_ = shutdown(context.Background())
	}()

	spanCtx, span := StartSpan(ctx, "grove-test-tracer", "e2e-span")
	span.SetAttributes(
		attribute.String("test.key", "value"),
		attribute.Int("test.count", 42),
	)

	traceID := TraceIDFromContext(spanCtx)
	spanID := SpanIDFromContext(spanCtx)

	if traceID == "" {
		t.Fatal("expected non-empty traceID when tracer is active")
	}
	if spanID == "" {
		t.Fatal("expected non-empty spanID when tracer is active")
	}

	span.End()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := shutdown(shutdownCtx); err != nil {
		t.Fatalf("shutdown failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "e2e-span") {
		t.Fatalf("expected exporter buffer to contain 'e2e-span', got: %s", output)
	}
}
