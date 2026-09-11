package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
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

// Register 회원가입 핸들러
func (h *AuthHandler) Register(c *fiber.Ctx) error {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	if err := c.BodyParser(&req); err != nil || req.Email == "" || len(req.Password) < 6 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid email or password (min 6 characters)",
		})
	}

	hashedPassword, err := hashPassword(req.Password)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to hash password"})
	}

	userID := uuid.NewString()
	user, err := h.queries.CreateUser(c.Context(), db.CreateUserParams{
		ID:           userID,
		Email:        req.Email,
		PasswordHash: hashedPassword,
		Role:         "user",
	})
	if err != nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "Email already exists or registration failed"})
	}

	token := generateToken(user.ID)
	session := SessionUser{
		UserID: user.ID,
		Email:  user.Email,
		Role:   user.Role,
	}

	// L1/L2 CSC 캐시에 토큰 저장 (24시간 유효)
	if h.cache != nil {
		_ = h.cache.Set(c.Context(), fmt.Sprintf("token:%s", token), session, 24*time.Hour)
	}

	// 비동기 이벤트 발행 (Welcome Email 발송 등)
	if h.eventBus != nil {
		_, _ = h.eventBus.Publish(c.Context(), "user.registered", map[string]any{
			"user_id": user.ID,
			"email":   user.Email,
		})
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"token": token,
		"user":  session,
	})
}

// Login 로그인 핸들러
func (h *AuthHandler) Login(c *fiber.Ctx) error {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}

	user, err := h.queries.GetUserByEmail(c.Context(), req.Email)
	if err != nil {
		if err == pgx.ErrNoRows {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Invalid email or password"})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database error"})
	}

	if !checkPasswordHash(req.Password, user.PasswordHash) {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Invalid email or password"})
	}

	token := generateToken(user.ID)
	session := SessionUser{
		UserID: user.ID,
		Email:  user.Email,
		Role:   user.Role,
	}

	// L1/L2 CSC 캐시 저장
	if h.cache != nil {
		_ = h.cache.Set(c.Context(), fmt.Sprintf("token:%s", token), session, 24*time.Hour)
	}

	return c.JSON(fiber.Map{
		"token": token,
		"user":  session,
	})
}

// AuthMiddleware 초고속 Edge 인증 미들웨어 (L1 로컬 인메모리 + L2 캐시 조회)
func (h *AuthHandler) AuthMiddleware() fiber.Handler {
	return func(c *fiber.Ctx) error {
		authHeader := c.Get("Authorization")
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Missing or invalid authorization header"})
		}

		token := strings.TrimPrefix(authHeader, "Bearer ")
		var session SessionUser

		// Cache에서 조회 (L1 메모리에 있으면 0ms에 반환)
		if h.cache != nil {
			found, err := h.cache.Get(c.Context(), fmt.Sprintf("token:%s", token), &session)
			if err == nil && found {
				c.Locals("user", session)
				return c.Next()
			}
		}

		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Session expired or invalid token"})
	}
}

// Me 내 정보 조회
func (h *AuthHandler) Me(c *fiber.Ctx) error {
	user, ok := c.Locals("user").(SessionUser)
	if !ok {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}
	return c.JSON(user)
}
