package middleware

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"

	"grove/internal/tracer"
)

func TestTracerMiddleware_Lifecycle(t *testing.T) {
	ctx := context.Background()

	// Initialize active tracer
	tp, shutdown, err := tracer.InitTracer(ctx, tracer.Config{
		ServiceName: "grove-gateway-test",
		Environment: "test",
		Enabled:     true,
		UseStdout:   true,
		Writer:      io.Discard,
	})
	if err != nil {
		t.Fatalf("failed to init tracer: %v", err)
	}
	defer func() { _ = shutdown(context.Background()) }()

	h := server.Default(server.WithHostPorts(":0"))
	h.Use(RequestID())
	h.Use(Tracer())

	h.GET("/test/trace", func(ctx context.Context, c *app.RequestContext) {
		span := tracer.SpanFromContext(ctx)
		if span == nil || !span.SpanContext().IsValid() {
			t.Error("expected valid span context in handler")
		}
		c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})

	w := ut.PerformRequest(h.Engine, http.MethodGet, "/test/trace", nil)
	resp := w.Result()

	if resp.StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode())
	}

	traceID := string(resp.Header.Peek(HeaderXTraceID))
	if traceID == "" {
		t.Fatal("expected non-empty X-Trace-ID header in response")
	}

	reqID := string(resp.Header.Peek(HeaderXRequestID))
	if reqID == "" {
		t.Fatal("expected non-empty X-Request-ID header in response")
	}

	_ = tp
}
