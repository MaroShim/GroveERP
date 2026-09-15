package middleware

import (
	"context"
	"fmt"

	"github.com/cloudwego/hertz/pkg/app"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.24.0"
	"go.opentelemetry.io/otel/trace"

	"grove/internal/tracer"
)

const (
	HeaderXTraceID   = "X-Trace-ID"
	tracerScopeName  = "grove/gateway"
)

// hertzHeaderCarrier adapts Hertz RequestContext to OpenTelemetry TextMapCarrier.
type hertzHeaderCarrier struct {
	c *app.RequestContext
}

func (h *hertzHeaderCarrier) Get(key string) string {
	return string(h.c.GetHeader(key))
}

func (h *hertzHeaderCarrier) Set(key, value string) {
	h.c.Header(key, value)
}

func (h *hertzHeaderCarrier) Keys() []string {
	var keys []string
	h.c.Request.Header.VisitAll(func(k, v []byte) {
		keys = append(keys, string(k))
	})
	return keys
}

// Tracer returns an HTTP middleware that starts an OpenTelemetry span for incoming requests.
func Tracer() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		carrier := &hertzHeaderCarrier{c: c}
		propagator := otel.GetTextMapPropagator()
		extractedCtx := propagator.Extract(ctx, carrier)

		method := string(c.Method())
		path := string(c.Path())
		spanName := fmt.Sprintf("%s %s", method, path)

		spanCtx, span := tracer.StartSpan(extractedCtx, tracerScopeName, spanName,
			trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(
				semconv.HTTPMethodKey.String(method),
				semconv.HTTPRouteKey.String(path),
				attribute.String("http.client_ip", c.ClientIP()),
				semconv.UserAgentOriginalKey.String(string(c.UserAgent())),
			),
		)
		defer span.End()

		reqID := GetRequestID(ctx)
		if reqID != "" {
			span.SetAttributes(attribute.String("request.id", reqID))
		}

		traceID := tracer.TraceIDFromContext(spanCtx)
		if traceID != "" {
			c.Header(HeaderXTraceID, traceID)
		}

		// Propagate span context down the handler chain
		c.Next(spanCtx)

		statusCode := c.Response.StatusCode()
		span.SetAttributes(semconv.HTTPStatusCodeKey.Int(statusCode))

		if statusCode >= 400 {
			span.SetStatus(codes.Error, fmt.Sprintf("HTTP %d", statusCode))
		} else {
			span.SetStatus(codes.Ok, "OK")
		}
	}
}
