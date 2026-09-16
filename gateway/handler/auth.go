package handler

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"grove/gateway/middleware"
	"grove/gateway/web"
	"grove/internal/apperror"
	"grove/services/auth"
)

type AuthHandler struct {
	jwtSecret string
	provider  auth.AuthProvider
	templates *template.Template
}

func NewAuthHandler(secret string, provider ...auth.AuthProvider) *AuthHandler {
	var p auth.AuthProvider
	if len(provider) > 0 && provider[0] != nil {
		p = provider[0]
	} else {
		p = auth.NewInProcessAuthProvider(secret, "")
	}

	tmpl, _ := web.LoadTemplates()

	return &AuthHandler{
		jwtSecret: secret,
		provider:  p,
		templates: tmpl,
	}
}

type IssueTokenPayload struct {
	UserID string `json:"user_id"`
	Email  string `json:"email"`
	Role   string `json:"role"`
}

func (h *AuthHandler) IssueToken(ctx context.Context, c *app.RequestContext) {
	var payload IssueTokenPayload
	if err := c.BindAndValidate(&payload); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "invalid credentials payload", consts.StatusBadRequest, err))
		return
	}

	if payload.UserID == "" {
		payload.UserID = "usr_guest"
	}
	if payload.Role == "" {
		payload.Role = "member"
	}

	token, err := auth.GenerateToken(payload.UserID, payload.Email, payload.Role, h.jwtSecret, 24*time.Hour)
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to generate token", consts.StatusInternalServerError, err))
		return
	}

	c.JSON(consts.StatusOK, map[string]any{
		"token":      token,
		"token_type": "Bearer",
		"expires_in": 86400,
	})
}

type LoginPayload struct {
	Email      string `json:"email" form:"email"`
	Password   string `json:"password" form:"password"`
	ClientHash string `json:"client_hash" form:"client_hash"`
}

// Login handles user authentication via JSON API or htmx dashboard modal.
func (h *AuthHandler) Login(ctx context.Context, c *app.RequestContext) {
	var payload LoginPayload
	if err := c.BindAndValidate(&payload); err != nil {
		if isHXRequest(c) {
			c.Header("Content-Type", "text/html; charset=utf-8")
			c.String(http.StatusOK, `<div id="login-alert-container"><div class="alert alert-error">Invalid login request payload.</div></div>`)
			return
		}
		c.Error(apperror.New(apperror.ErrInvalidInput, "invalid login payload", consts.StatusBadRequest))
		return
	}

	credential := payload.ClientHash
	if credential == "" {
		credential = payload.Password
	}

	if payload.Email == "" || credential == "" {
		if isHXRequest(c) {
			c.Header("Content-Type", "text/html; charset=utf-8")
			c.String(http.StatusOK, `<div id="login-alert-container"><div class="alert alert-error">Email and password or client_hash are required.</div></div>`)
			return
		}
		c.Error(apperror.New(apperror.ErrInvalidInput, "email and credentials are required", consts.StatusBadRequest))
		return
	}

	claims, token, err := h.provider.Authenticate(ctx, payload.Email, credential)
	if err != nil {
		if isHXRequest(c) {
			c.Header("Content-Type", "text/html; charset=utf-8")
			c.String(http.StatusOK, `<div id="login-alert-container"><div class="alert alert-error">Authentication failed: Invalid credentials.</div></div>`)
			return
		}
		c.Error(apperror.Wrap(apperror.ErrUnauthorized, "invalid email or password", consts.StatusUnauthorized, err))
		return
	}

	// Set auth cookie
	c.SetCookie(middleware.CookieTokenName, token, 86400, "/", "", protocol.CookieSameSiteLaxMode, false, true)

	if isHXRequest(c) {
		c.Header("Content-Type", "text/html; charset=utf-8")
		var sb strings.Builder
		data := map[string]any{"User": claims}
		if err := h.templates.ExecuteTemplate(&sb, "auth-bar", data); err != nil {
			c.String(http.StatusInternalServerError, "Render error: %v", err)
			return
		}
		// Include OOB swap to close modal
		sb.WriteString(`<div id="modal-container" hx-swap-oob="innerHTML"></div>`)
		c.String(http.StatusOK, sb.String())
		return
	}

	c.JSON(consts.StatusOK, map[string]any{
		"token":      token,
		"token_type": "Bearer",
		"expires_in": 86400,
		"user":       claims,
	})
}

// Logout clears the session cookie and updates the dashboard UI.
func (h *AuthHandler) Logout(ctx context.Context, c *app.RequestContext) {
	// Expire cookie
	c.SetCookie(middleware.CookieTokenName, "", -1, "/", "", protocol.CookieSameSiteLaxMode, false, true)

	if isHXRequest(c) {
		c.Header("Content-Type", "text/html; charset=utf-8")
		var sb strings.Builder
		data := map[string]any{"User": nil}
		if err := h.templates.ExecuteTemplate(&sb, "auth-bar", data); err != nil {
			c.String(http.StatusInternalServerError, "Render error: %v", err)
			return
		}
		c.String(http.StatusOK, sb.String())
		return
	}

	c.JSON(consts.StatusOK, map[string]any{
		"status": "logged_out",
	})
}

// GetAuthModal returns the login dialog HTML fragment for htmx.
func (h *AuthHandler) GetAuthModal(ctx context.Context, c *app.RequestContext) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	var sb strings.Builder
	if err := h.templates.ExecuteTemplate(&sb, "auth-modal", nil); err != nil {
		c.String(http.StatusInternalServerError, fmt.Sprintf("Template error: %v", err))
		return
	}
	c.String(http.StatusOK, sb.String())
}

// GetAuthStatus returns the current auth-bar HTML fragment.
func (h *AuthHandler) GetAuthStatus(ctx context.Context, c *app.RequestContext) {
	user := middleware.GetCurrentUser(ctx)
	c.Header("Content-Type", "text/html; charset=utf-8")
	var sb strings.Builder
	if err := h.templates.ExecuteTemplate(&sb, "auth-bar", map[string]any{"User": user}); err != nil {
		c.String(http.StatusInternalServerError, fmt.Sprintf("Template error: %v", err))
		return
	}
	c.String(http.StatusOK, sb.String())
}

func isHXRequest(c *app.RequestContext) bool {
	return string(c.GetHeader("HX-Request")) == "true"
}
