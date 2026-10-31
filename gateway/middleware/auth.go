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

const CookieTokenName = "grove_token"

// AuthMiddleware inspects the Authorization header or grove_token cookie and verifies the JWT token.
func AuthMiddleware(secret string, exemptPrefixes ...string) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		path := string(c.Request.URI().Path())

		// Extract token from Authorization header or cookie
		var tokenStr string
		authHeader := string(c.GetHeader("Authorization"))
		if authHeader != "" && strings.HasPrefix(authHeader, "Bearer ") {
			tokenStr = strings.TrimPrefix(authHeader, "Bearer ")
		} else if cookie := string(c.Cookie(CookieTokenName)); cookie != "" {
			tokenStr = cookie
		}

		if tokenStr != "" {
			claims, err := auth.ValidateToken(tokenStr, secret)
			if err == nil && claims != nil {
				// Inject authenticated claims into request context
				ctx = context.WithValue(ctx, userContextKey{}, claims)
				c.Set("user", claims)
				c.Next(ctx)
				return
			}
		}

		// Check exempt paths if no valid token
		for _, prefix := range exemptPrefixes {
			if prefix == "/" {
				if path == "/" {
					c.Next(ctx)
					return
				}
				continue
			}
			if strings.HasPrefix(path, prefix) {
				c.Next(ctx)
				return
			}
		}

		c.Error(apperror.New(apperror.ErrUnauthorized, "missing or invalid authentication credentials", consts.StatusUnauthorized))
		c.Abort()
	}
}

// RequireRole enforces that the authenticated user possesses one of the required roles.
func RequireRole(roles ...string) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		user := GetCurrentUser(ctx)
		if user == nil {
			c.Error(apperror.New(apperror.ErrUnauthorized, "authentication required", consts.StatusUnauthorized))
			c.Abort()
			return
		}

		if !auth.HasRole(user.Role, roles...) {
			c.Error(apperror.New(apperror.ErrForbidden, "insufficient role permissions", consts.StatusForbidden))
			c.Abort()
			return
		}

		c.Next(ctx)
	}
}

// RequirePermission enforces that the authenticated user possesses the specified granular permission.
func RequirePermission(perm string) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		user := GetCurrentUser(ctx)
		if user == nil {
			c.Error(apperror.New(apperror.ErrUnauthorized, "authentication required", consts.StatusUnauthorized))
			c.Abort()
			return
		}

		if !auth.HasPermission(user.Role, perm) {
			c.Error(apperror.New(apperror.ErrForbidden, "insufficient permissions: "+perm+" required", consts.StatusForbidden))
			c.Abort()
			return
		}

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
