package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/utils"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"ms2/internal/gateway/db"
	"ms2/pkg/cache"
	"ms2/pkg/eventbus"
)

// SessionUser 캐시에 저장되는 유저 세션 정보 (L1/L2 CSC)
type SessionUser struct {
	UserID string `json:"user_id"`
	Email  string `json:"email"`
	Role   string `json:"role"`
}

type AuthHandler struct {
	queries  *db.Queries
	cache    cache.Cache
	eventBus eventbus.EventBus
}

func NewAuthHandler(queries *db.Queries, cache cache.Cache, eventBus eventbus.EventBus) *AuthHandler {
	return &AuthHandler{
		queries:  queries,
		cache:    cache,
		eventBus: eventBus,
	}
}

func hashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

func checkPasswordHash(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

func generateToken(userID string) string {
	raw := fmt.Sprintf("%s-%d-%s", userID, time.Now().UnixNano(), uuid.NewString())
	hash := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(hash[:])
}

// Register 회원가입 핸들러 (Hertz)
func (h *AuthHandler) Register(ctx context.Context, c *app.RequestContext) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	if err := c.BindJSON(&req); err != nil || req.Email == "" || len(req.Password) < 6 {
		c.JSON(consts.StatusBadRequest, utils.H{
			"error": "Invalid email or password (min 6 characters)",
		})
		return
	}

	hashedPassword, err := hashPassword(req.Password)
	if err != nil {
		c.JSON(consts.StatusInternalServerError, utils.H{"error": "Failed to hash password"})
		return
	}

	userID := uuid.NewString()
	user, err := h.queries.CreateUser(ctx, db.CreateUserParams{
		ID:           userID,
		Email:        req.Email,
		PasswordHash: hashedPassword,
		Role:         "user",
	})
	if err != nil {
		c.JSON(consts.StatusConflict, utils.H{"error": "Email already exists or registration failed"})
		return
	}

	token := generateToken(user.ID)
	session := SessionUser{
		UserID: user.ID,
		Email:  user.Email,
		Role:   user.Role,
	}

	// L1/L2 CSC 캐시에 토큰 저장 (24시간 유효)
	if h.cache != nil {
		_ = h.cache.Set(ctx, fmt.Sprintf("token:%s", token), session, 24*time.Hour)
	}

	// 비동기 이벤트 발행 (Welcome Email 발송 등)
	if h.eventBus != nil {
		_, _ = h.eventBus.Publish(ctx, "user.registered", map[string]any{
			"user_id": user.ID,
			"email":   user.Email,
		})
	}

	c.JSON(consts.StatusCreated, utils.H{
		"token": token,
		"user":  session,
	})
}

// Login 로그인 핸들러 (Hertz)
func (h *AuthHandler) Login(ctx context.Context, c *app.RequestContext) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	if err := c.BindJSON(&req); err != nil {
		c.JSON(consts.StatusBadRequest, utils.H{"error": "Invalid request body"})
		return
	}

	user, err := h.queries.GetUserByEmail(ctx, req.Email)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(consts.StatusUnauthorized, utils.H{"error": "Invalid email or password"})
			return
		}
		c.JSON(consts.StatusInternalServerError, utils.H{"error": "Database error"})
		return
	}

	if !checkPasswordHash(req.Password, user.PasswordHash) {
		c.JSON(consts.StatusUnauthorized, utils.H{"error": "Invalid email or password"})
		return
	}

	token := generateToken(user.ID)
	session := SessionUser{
		UserID: user.ID,
		Email:  user.Email,
		Role:   user.Role,
	}

	// L1/L2 CSC 캐시 저장
	if h.cache != nil {
		_ = h.cache.Set(ctx, fmt.Sprintf("token:%s", token), session, 24*time.Hour)
	}

	c.JSON(consts.StatusOK, utils.H{
		"token": token,
		"user":  session,
	})
}

// AuthMiddleware 초고속 Edge 인증 미들웨어 (Hertz + L1/L2 CSC)
func (h *AuthHandler) AuthMiddleware() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		authHeader := string(c.GetHeader("Authorization"))
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			c.AbortWithStatusJSON(consts.StatusUnauthorized, utils.H{"error": "Missing or invalid authorization header"})
			return
		}

		token := strings.TrimPrefix(authHeader, "Bearer ")
		var session SessionUser

		// Cache에서 조회 (L1 메모리에 있으면 0ms에 반환)
		if h.cache != nil {
			found, err := h.cache.Get(ctx, fmt.Sprintf("token:%s", token), &session)
			if err == nil && found {
				c.Set("user", session)
				c.Next(ctx)
				return
			}
		}

		c.AbortWithStatusJSON(consts.StatusUnauthorized, utils.H{"error": "Session expired or invalid token"})
	}
}

// Me 내 정보 조회 (Hertz)
func (h *AuthHandler) Me(ctx context.Context, c *app.RequestContext) {
	val, exists := c.Get("user")
	if !exists {
		c.JSON(consts.StatusUnauthorized, utils.H{"error": "Unauthorized"})
		return
	}
	user, ok := val.(SessionUser)
	if !ok {
		c.JSON(consts.StatusUnauthorized, utils.H{"error": "Unauthorized"})
		return
	}
	c.JSON(consts.StatusOK, user)
}
