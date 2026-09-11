package gateway

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/middlewares/server/recovery"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/utils"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/hertz-contrib/cors"

	billingv1 "ms2/kitex_gen/billing/v1"
	profilev1 "ms2/kitex_gen/profile/v1"
	"ms2/pkg/bridge"
	"ms2/pkg/config"
)

// Server Gateway Hertz HTTP 서버
type Server struct {
	h             *server.Hertz
	cfg           *config.Config
	authHandler   *AuthHandler
	profileBridge bridge.ProfileBridge
	billingBridge bridge.BillingBridge
}

// NewServer Gateway 서버 생성 (Hertz)
func NewServer(
	cfg *config.Config,
	authHandler *AuthHandler,
	profileBridge bridge.ProfileBridge,
	billingBridge bridge.BillingBridge,
) *Server {
	addr := fmt.Sprintf(":%d", cfg.App.HTTPPort)
	h := server.Default(
		server.WithHostPorts(addr),
		server.WithReadTimeout(cfg.App.ReadTimeout),
		server.WithWriteTimeout(cfg.App.WriteTimeout),
	)

	s := &Server{
		h:             h,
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
	// 1. Recovery
	s.h.Use(recovery.Recovery())

	// 2. CORS
	s.h.Use(cors.New(cors.Config{
		AllowAllOrigins:  true,
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}))
}

func (s *Server) setupRoutes() {
	api := s.h.Group("/api/v1")

	// 헬스 체크
	api.GET("/health", func(ctx context.Context, c *app.RequestContext) {
		c.JSON(consts.StatusOK, utils.H{
			"status": "ok",
			"engine": "Hertz",
			"mode":   s.cfg.App.Mode,
			"time":   time.Now().UTC(),
		})
	})

	// Auth (일체형)
	authGroup := api.Group("/auth")
	authGroup.POST("/register", s.authHandler.Register)
	authGroup.POST("/login", s.authHandler.Login)
	authGroup.GET("/me", s.authHandler.AuthMiddleware(), s.authHandler.Me)

	// Protected Routes (인증 필수)
	protected := api.Group("", s.authHandler.AuthMiddleware())

	// Profile API (Bridge 통신)
	profileGroup := protected.Group("/profile")
	profileGroup.GET("", s.handleGetProfile)
	profileGroup.PUT("", s.handleUpdateProfile)

	// Billing API (Bridge 통신)
	billingGroup := protected.Group("/billing")
	billingGroup.GET("/account", s.handleGetAccount)
	billingGroup.POST("/deposit", s.handleDeposit)
	billingGroup.POST("/withdraw", s.handleWithdraw)
	billingGroup.GET("/transactions", s.handleGetTransactions)
}

// Profile Handlers
func (s *Server) handleGetProfile(ctx context.Context, c *app.RequestContext) {
	user := c.MustGet("user").(SessionUser)
	res, err := s.profileBridge.GetProfile(ctx, &profilev1.GetProfileRequest{
		UserId: user.UserID,
	})
	if err != nil {
		c.JSON(consts.StatusInternalServerError, utils.H{"error": err.Error()})
		return
	}
	c.JSON(consts.StatusOK, res.Profile)
}

func (s *Server) handleUpdateProfile(ctx context.Context, c *app.RequestContext) {
	user := c.MustGet("user").(SessionUser)
	var req struct {
		Nickname  string `json:"nickname"`
		Bio       string `json:"bio"`
		AvatarUrl string `json:"avatar_url"`
	}
	if err := c.BindJSON(&req); err != nil {
		c.JSON(consts.StatusBadRequest, utils.H{"error": "Invalid request body"})
		return
	}

	res, err := s.profileBridge.UpdateProfile(ctx, &profilev1.UpdateProfileRequest{
		UserId:    user.UserID,
		Nickname:  req.Nickname,
		Bio:       req.Bio,
		AvatarUrl: req.AvatarUrl,
	})
	if err != nil {
		c.JSON(consts.StatusInternalServerError, utils.H{"error": err.Error()})
		return
	}
	c.JSON(consts.StatusOK, res.Profile)
}

// Billing Handlers
func (s *Server) handleGetAccount(ctx context.Context, c *app.RequestContext) {
	user := c.MustGet("user").(SessionUser)
	res, err := s.billingBridge.GetAccount(ctx, &billingv1.GetAccountRequest{
		UserId: user.UserID,
	})
	if err != nil {
		c.JSON(consts.StatusInternalServerError, utils.H{"error": err.Error()})
		return
	}
	c.JSON(consts.StatusOK, res.Account)
}

func (s *Server) handleDeposit(ctx context.Context, c *app.RequestContext) {
	user := c.MustGet("user").(SessionUser)
	var req struct {
		Amount         int64  `json:"amount"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if err := c.BindJSON(&req); err != nil || req.Amount <= 0 {
		c.JSON(consts.StatusBadRequest, utils.H{"error": "Amount must be greater than 0"})
		return
	}

	res, err := s.billingBridge.Deposit(ctx, &billingv1.DepositRequest{
		UserId:         user.UserID,
		Amount:         req.Amount,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		c.JSON(consts.StatusInternalServerError, utils.H{"error": err.Error()})
		return
	}
	c.JSON(consts.StatusOK, utils.H{
		"account":     res.Account,
		"transaction": res.Transaction,
	})
}

func (s *Server) handleWithdraw(ctx context.Context, c *app.RequestContext) {
	user := c.MustGet("user").(SessionUser)
	var req struct {
		Amount         int64  `json:"amount"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if err := c.BindJSON(&req); err != nil || req.Amount <= 0 {
		c.JSON(consts.StatusBadRequest, utils.H{"error": "Amount must be greater than 0"})
		return
	}

	res, err := s.billingBridge.Withdraw(ctx, &billingv1.WithdrawRequest{
		UserId:         user.UserID,
		Amount:         req.Amount,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		c.JSON(consts.StatusBadRequest, utils.H{"error": err.Error()})
		return
	}
	c.JSON(consts.StatusOK, utils.H{
		"account":     res.Account,
		"transaction": res.Transaction,
	})
}

func (s *Server) handleGetTransactions(ctx context.Context, c *app.RequestContext) {
	user := c.MustGet("user").(SessionUser)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))

	res, err := s.billingBridge.GetTransactions(ctx, &billingv1.GetTransactionsRequest{
		UserId: user.UserID,
		Limit:  int32(limit),
		Offset: int32(offset),
	})
	if err != nil {
		c.JSON(consts.StatusInternalServerError, utils.H{"error": err.Error()})
		return
	}
	c.JSON(consts.StatusOK, res.Transactions)
}

// Start 서버 시작
func (s *Server) Start() error {
	return s.h.Run()
}

// Spin 서버 실행 (Hertz Spin)
func (s *Server) Spin() {
	s.h.Spin()
}

// Hertz 인스턴스 반환
func (s *Server) Hertz() *server.Hertz {
	return s.h
}
