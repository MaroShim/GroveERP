package middleware

import (
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"grove/internal/apperror"
	"grove/services/auth"
)

type userContextKey struct{}

// AuthMiddleware inspects the Authorization header and verifies the JWT token.
func AuthMiddleware(secret string, exemptPrefixes ...string) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		path := string(c.Request.URI().Path())

		// Check exempt paths
		for _, prefix := range exemptPrefixes {
			if strings.HasPrefix(path, prefix) {
				c.Next(ctx)
				return
			}
		}

		authHeader := string(c.GetHeader("Authorization"))
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			c.Error(apperror.New(apperror.ErrUnauthorized, "missing or invalid authorization header", consts.StatusUnauthorized))
			c.Abort()
			return
		}

		tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
		claims, err := auth.ValidateToken(tokenStr, secret)
		if err != nil {
			c.Error(apperror.Wrap(apperror.ErrUnauthorized, "invalid or expired token", consts.StatusUnauthorized, err))
			c.Abort()
			return
		}

		// Inject authenticated claims into request context
		ctx = context.WithValue(ctx, userContextKey{}, claims)
		c.Set("user", claims)

		c.Next(ctx)
	}
}

// GetCurrentUser retrieves the authenticated UserClaims from context.
func GetCurrentUser(ctx context.Context) *auth.UserClaims {
	if v, ok := ctx.Value(userContextKey{}).(*auth.UserClaims); ok {
		return v
	}
	return nil
}
