package gateway

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/bytedance/sonic"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/compress"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"

	billingv1 "ms2/gen/billing/v1"
	profilev1 "ms2/gen/profile/v1"
	"ms2/pkg/bridge"
	"ms2/pkg/config"
)

// Server Gateway Fiber HTTP 서버
type Server struct {
	app           *fiber.App
	cfg           *config.Config
	authHandler   *AuthHandler
	profileBridge bridge.ProfileBridge
	billingBridge bridge.BillingBridge
}

// NewServer Gateway 서버 생성
func NewServer(
	cfg *config.Config,
	authHandler *AuthHandler,
	profileBridge bridge.ProfileBridge,
	billingBridge bridge.BillingBridge,
) *Server {
	app := fiber.New(fiber.Config{
		Prefork:       cfg.App.Prefork,
		ServerHeader:  "MS2-Gateway",
		StrictRouting: false,
		CaseSensitive: true,
		JSONEncoder:   sonic.Marshal,
		JSONDecoder:   sonic.Unmarshal,
		ReadTimeout:   cfg.App.ReadTimeout,
		WriteTimeout:  cfg.App.WriteTimeout,
	})

	s := &Server{
		app:           app,
		cfg:           cfg,
		authHandler:   authHandler,
		profileBridge: profileBridge,
		billingBridge: billingBridge,
	}

	s.setupMiddlewares()
	s.setupRoutes()

	return s
}

func (s *Server) setupMiddlewares() {
	// 1. Recover panic
	s.app.Use(recover.New())

	// 2. Logger
	s.app.Use(logger.New(logger.Config{
		Format: "[${time}] ${status} - ${latency} ${method} ${path}\n",
	}))

	// 3. CORS
	s.app.Use(cors.New())

	// 4. Compress (Gzip/Brotli)
	s.app.Use(compress.New(compress.Config{
		Level: compress.LevelBestSpeed,
	}))

	// 5. Rate Limiter (Prevent abuse)
	s.app.Use(limiter.New(limiter.Config{
		Max:        100,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{
				"error": "Too many requests, please slow down.",
			})
		},
	}))
}

func (s *Server) setupRoutes() {
	api := s.app.Group("/api/v1")

	// 헬스 체크
	api.Get("/health", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{
			"status": "ok",
			"mode":   s.cfg.App.Mode,
			"time":   time.Now().UTC(),
		})
	})

	// Auth (일체형)
	authGroup := api.Group("/auth")
	authGroup.Post("/register", s.authHandler.Register)
	authGroup.Post("/login", s.authHandler.Login)
	authGroup.Get("/me", s.authHandler.AuthMiddleware(), s.authHandler.Me)

	// Protected Routes (인증 필수)
	protected := api.Group("", s.authHandler.AuthMiddleware())

	// Profile API (Bridge 통신)
	profileGroup := protected.Group("/profile")
	profileGroup.Get("", s.handleGetProfile)
	profileGroup.Put("", s.handleUpdateProfile)

	// Billing API (Bridge 통신)
	billingGroup := protected.Group("/billing")
	billingGroup.Get("/account", s.handleGetAccount)
	billingGroup.Post("/deposit", s.handleDeposit)
	billingGroup.Post("/withdraw", s.handleWithdraw)
	billingGroup.Get("/transactions", s.handleGetTransactions)
}

// Profile Handlers
func (s *Server) handleGetProfile(c *fiber.Ctx) error {
	user := c.Locals("user").(SessionUser)
	res, err := s.profileBridge.GetProfile(c.Context(), &profilev1.GetProfileRequest{
		UserId: user.UserID,
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(res.Profile)
}

func (s *Server) handleUpdateProfile(c *fiber.Ctx) error {
	user := c.Locals("user").(SessionUser)
	var req struct {
		Nickname  string `json:"nickname"`
		Bio       string `json:"bio"`
		AvatarUrl string `json:"avatar_url"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}

	res, err := s.profileBridge.UpdateProfile(c.Context(), &profilev1.UpdateProfileRequest{
		UserId:    user.UserID,
		Nickname:  req.Nickname,
		Bio:       req.Bio,
		AvatarUrl: req.AvatarUrl,
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(res.Profile)
}

// Billing Handlers
func (s *Server) handleGetAccount(c *fiber.Ctx) error {
	user := c.Locals("user").(SessionUser)
	res, err := s.billingBridge.GetAccount(c.Context(), &billingv1.GetAccountRequest{
		UserId: user.UserID,
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(res.Account)
}

func (s *Server) handleDeposit(c *fiber.Ctx) error {
	user := c.Locals("user").(SessionUser)
	var req struct {
		Amount         int64  `json:"amount"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if err := c.BodyParser(&req); err != nil || req.Amount <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Amount must be greater than 0"})
	}

	res, err := s.billingBridge.Deposit(c.Context(), &billingv1.DepositRequest{
		UserId:         user.UserID,
		Amount:         req.Amount,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{
		"account":     res.Account,
		"transaction": res.Transaction,
	})
}

func (s *Server) handleWithdraw(c *fiber.Ctx) error {
	user := c.Locals("user").(SessionUser)
	var req struct {
		Amount         int64  `json:"amount"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if err := c.BodyParser(&req); err != nil || req.Amount <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Amount must be greater than 0"})
	}

	res, err := s.billingBridge.Withdraw(c.Context(), &billingv1.WithdrawRequest{
		UserId:         user.UserID,
		Amount:         req.Amount,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{
		"account":     res.Account,
		"transaction": res.Transaction,
	})
}

func (s *Server) handleGetTransactions(c *fiber.Ctx) error {
	user := c.Locals("user").(SessionUser)
	limit, _ := strconv.Atoi(c.Query("limit", "20"))
	offset, _ := strconv.Atoi(c.Query("offset", "0"))

	res, err := s.billingBridge.GetTransactions(c.Context(), &billingv1.GetTransactionsRequest{
		UserId: user.UserID,
		Limit:  int32(limit),
		Offset: int32(offset),
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(res.Transactions)
}

// Start 서버 시작
func (s *Server) Start() error {
	addr := fmt.Sprintf(":%d", s.cfg.App.HTTPPort)
	return s.app.Listen(addr)
}

// Shutdown 서버 종료
func (s *Server) Shutdown() error {
	return s.app.Shutdown()
}

// Test Fiber 내장 테스팅 헬퍼
func (s *Server) Test(req *http.Request, msTimeout ...int) (*http.Response, error) {
	return s.app.Test(req, msTimeout...)
}

