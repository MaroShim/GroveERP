package middleware

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/google/uuid"
)

const HeaderXRequestID = "X-Request-ID"

type requestIDKey struct{}

// RequestID extracts or generates an X-Request-ID for every incoming request.
func RequestID() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		reqID := string(c.GetHeader(HeaderXRequestID))
		if reqID == "" {
			reqID = uuid.New().String()
		}

		c.Header(HeaderXRequestID, reqID)
		ctx = context.WithValue(ctx, requestIDKey{}, reqID)

		c.Next(ctx)
	}
}

// GetRequestID retrieves the request ID from context.
func GetRequestID(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDKey{}).(string); ok {
		return v
	}
	return ""
}
