package handler

import (
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"grove/internal/apperror"
	"grove/services/auth"
)

type AuthHandler struct {
	jwtSecret string
}

func NewAuthHandler(secret string) *AuthHandler {
	return &AuthHandler{jwtSecret: secret}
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
