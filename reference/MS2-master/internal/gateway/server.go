package gateway

import (
	"context"
	"ms2/infrastructure/observability"
	"ms2/internal/auth"
	"ms2/internal/exchange"
	"ms2/internal/lib/bootstrap"
	"ms2/internal/lib/types"
	"ms2/internal/payment"
	"ms2/internal/store"
	cache "ms2/pkg/cache"
	"ms2/pkg/transport"
	"net/http"
	"time"

	exchangev1 "ms2/internal/gen/proto/exchange/v1"
	"ms2/internal/gen/proto/exchange/v1/exchangev1connect"
	paymentv1 "ms2/internal/gen/proto/payment/v1"
	"ms2/internal/gen/proto/payment/v1/paymentv1connect"
	storev1 "ms2/internal/gen/proto/store/v1"
	"ms2/internal/gen/proto/store/v1/storev1connect"

	"connectrpc.com/connect"
	"github.com/bytedance/sonic"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"github.com/gofiber/contrib/otelfiber/v2"
)

type Server struct {
	app   *fiber.App
	cfg   *bootstrap.Config
	cache *cache.Cache
	svcs  *types.ServiceSet
	port  string
}

// NewServer creates a new Server instance.
func NewServer(
	cfg *bootstrap.Config,
	cache *cache.Cache,
	svcs *types.ServiceSet,
) *Server {
	app := fiber.New(fiber.Config{
		AppName:     "MS2 Gateway",
		Prefork:     false, // Disabled for predictable behavior in SWK binary
		JSONEncoder: sonic.Marshal,
		JSONDecoder: sonic.Unmarshal,
	})

	app.Use(recover.New())

	// 2. Rate Limiting (Abuse prevention)
	app.Use(limiter.New(limiter.Config{
		Max:               500,
		Expiration:        1 * time.Second,
		LimiterMiddleware: limiter.SlidingWindow{},
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
	}))
	app.Use(transport.ProtocolMiddleware())

	// Add Observability Middlewares
	app.Use(otelfiber.Middleware())
	app.Use(observability.PromMiddleware())

	return &Server{
		app:   app,
		cfg:   cfg,
		cache: cache,
		svcs:  svcs,
		port:  cfg.Get("PORT", "3000"),
	}
}

// CreateConnectHandler merges all business service Connect handlers into one.
func (s *Server) CreateConnectHandler() http.Handler {
	mux := http.NewServeMux()

	// Register Auth modular handler
	path, handler := auth.NewHandler(s.svcs.Auth)
	mux.Handle(path, handler)

	// Register other business service handlers
	opts := transport.StandardServerOptions()
	mux.Handle(paymentv1connect.NewPaymentServiceHandler(&PaymentGatewayHandler{s.svcs.Payment}, opts...))
	mux.Handle(exchangev1connect.NewExchangeServiceHandler(&ExchangeGatewayHandler{s.svcs.Exchange}, opts...))
	mux.Handle(storev1connect.NewStoreServiceHandler(&StoreGatewayHandler{s.svcs.Store}, opts...))

	return mux
}

type PaymentGatewayHandler struct{ svc payment.Service }

func (h *PaymentGatewayHandler) ProcessPayment(ctx context.Context, req *connect.Request[paymentv1.ProcessPaymentRequest]) (*connect.Response[paymentv1.ProcessPaymentResponse], error) {
	// Extract userID from context (set by AuthMiddleware in Gateway)
	// Note: In a real gRPC/Connect interceptor, we would extract this from headers/context.
	// Since this handler is called within the Gateway, we can get it from the context if passed.
	userID := req.Msg.UserId
	if userID == "" {
		// Fallback to searching context if not in message
		if val, ok := ctx.Value("user_id").(string); ok {
			userID = val
		}
	}

	if err := h.svc.ProcessPayment(ctx, userID, req.Msg.RequestId, req.Msg.Amount); err != nil {
		return nil, err
	}
	return connect.NewResponse(&paymentv1.ProcessPaymentResponse{Success: true, Message: "Gateway: Payment processed"}), nil
}

func (h *PaymentGatewayHandler) ChargeWallet(ctx context.Context, req *connect.Request[paymentv1.ChargeWalletRequest]) (*connect.Response[paymentv1.ChargeWalletResponse], error) {
	// Support auth middleware extraction
	userID := req.Msg.UserId
	if userID == "" {
		if val, ok := ctx.Value("user_id").(string); ok {
			userID = val
		}
	}

	newBalance, err := h.svc.ChargeWallet(ctx, userID, req.Msg.Amount, req.Msg.RequestId)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&paymentv1.ChargeWalletResponse{Success: true, NewBalance: newBalance}), nil
}

func (h *PaymentGatewayHandler) PurchaseProduct(ctx context.Context, req *connect.Request[paymentv1.PurchaseProductRequest]) (*connect.Response[paymentv1.PurchaseProductResponse], error) {
	userID := req.Msg.UserId
	if userID == "" {
		if val, ok := ctx.Value("user_id").(string); ok {
			userID = val
		}
	}

	txID, err := h.svc.PurchaseProduct(ctx, userID, req.Msg.ProductId, req.Msg.Price, req.Msg.RequestId)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&paymentv1.PurchaseProductResponse{Success: true, TransactionId: txID}), nil
}

type ExchangeGatewayHandler struct{ svc exchange.Service }

func (h *ExchangeGatewayHandler) PlaceOrder(ctx context.Context, req *connect.Request[exchangev1.PlaceOrderRequest]) (*connect.Response[exchangev1.PlaceOrderResponse], error) {
	order := &exchange.Order{Symbol: req.Msg.Symbol, Quantity: req.Msg.Quantity, Price: req.Msg.Price, Side: req.Msg.Side}
	err := h.svc.PlaceOrder(ctx, order)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&exchangev1.PlaceOrderResponse{OrderId: order.ID, Status: "PLACED"}), nil
}

type StoreGatewayHandler struct{ svc store.Service }

func (h *StoreGatewayHandler) PurchaseItem(ctx context.Context, req *connect.Request[storev1.PurchaseItemRequest]) (*connect.Response[storev1.PurchaseItemResponse], error) {
	res, err := h.svc.PurchaseItem(ctx, req.Msg.ItemId, req.Msg.Quantity, req.Msg.UserId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&storev1.PurchaseItemResponse{TransactionId: res.TransactionID, Success: res.Success, Message: res.Message}), nil
}

func (h *StoreGatewayHandler) ListItems(ctx context.Context, req *connect.Request[storev1.ListItemsRequest]) (*connect.Response[storev1.ListItemsResponse], error) {
	items, err := h.svc.ListItems(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	protoItems := make([]*storev1.StoreItem, len(items))
	for i, itm := range items {
		protoItems[i] = &storev1.StoreItem{
			Id:          itm.ID,
			Name:        itm.Name,
			Description: itm.Description,
			Price:       itm.Price,
			Stock:       itm.Stock,
		}
	}
	return connect.NewResponse(&storev1.ListItemsResponse{Items: protoItems}), nil
}

func (h *StoreGatewayHandler) AddItem(ctx context.Context, req *connect.Request[storev1.AddItemRequest]) (*connect.Response[storev1.AddItemResponse], error) {
	itemID, err := h.svc.AddItem(ctx, req.Msg.Name, req.Msg.Description, req.Msg.Price, req.Msg.Stock)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&storev1.AddItemResponse{ItemId: itemID, Success: true}), nil
}

func (h *StoreGatewayHandler) ListOrders(ctx context.Context, req *connect.Request[storev1.ListOrdersRequest]) (*connect.Response[storev1.ListOrdersResponse], error) {
	orders, err := h.svc.ListOrders(ctx, req.Msg.UserId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	protoOrders := make([]*storev1.Order, len(orders))
	for i, o := range orders {
		protoOrders[i] = &storev1.Order{
			Id:              o.ID,
			Price:           o.Price,
			Quantity:        o.Quantity,
			ItemName:        o.ItemName,
			ItemDescription: o.ItemDescription,
			CreatedAt:       o.CreatedAt,
		}
	}
	return connect.NewResponse(&storev1.ListOrdersResponse{Orders: protoOrders}), nil
}

func (s *Server) Start(ctx context.Context) error {
	observability.Info().Str("port", s.port).Msg("Gateway starting (Fiber + Connect gRPC Multiplexed)")

	// 1. Metrics & Health
	s.app.Get("/metrics", observability.MetricsHandler())
	s.app.Get("/health", func(c *fiber.Ctx) error {
		return transport.SendResponse(c, fiber.StatusOK, fiber.Map{"status": "ok"})
	})

	// 2. Register Service-specific REST Routes
	s.registerAuthRoutes()
	s.registerPaymentRoutes()
	s.registerStoreRoutes()
	s.registerExchangeRoutes()
	s.registerAdminRoutes()

	// 3. Create Connect Handler Mux
	connectMux := s.CreateConnectHandler()

	// 4. Start Email Service (Integrated Background Worker)
	if s.svcs.Email != nil {
		if err := s.svcs.Email.Start(ctx); err != nil {
			observability.Error().Err(err).Msg("Failed to start integrated Email Service")
		}
	}

	// 5. Wrap Fiber app for net/http compatibility
	fiberHandler := adaptor.FiberApp(s.app)

	// 6. Create Root Multiplexer
	rootHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Dynamic Routing: If Connect Mux can handle the request, let it.
		_, pattern := connectMux.(*http.ServeMux).Handler(r)
		if pattern != "" {
			connectMux.ServeHTTP(w, r)
			return
		}

		// Fallback to Fiber for everything else (REST, static files, etc.)
		fiberHandler.ServeHTTP(w, r)
	})

	// 7. Listen with h2c for performance
	observability.Info().Str("port", s.port).Msg("Listening for HTTP/JSON and Connect RPC")

	server := &http.Server{
		Addr:    ":" + s.port,
		Handler: h2c.NewHandler(rootHandler, &http2.Server{}),
	}

	// Handle graceful shutdown via context
	go func() {
		<-ctx.Done()
		observability.Info().Msg("Gateway context cancelled: shutting down server...")
		s.Shutdown(context.Background())
		server.Shutdown(context.Background())
	}()

	return server.ListenAndServe()
}

func (s *Server) Shutdown(ctx context.Context) error {
	observability.Info().Msg("Gateway shutting down")
	return s.app.ShutdownWithContext(ctx)
}

func (s *Server) registerPaymentRoutes() {
	paymentGroup := s.app.Group("/payment", s.AuthMiddleware)

	paymentGroup.Post("/charge", s.handleChargeWallet)
	paymentGroup.Post("/purchase", s.handlePurchaseProduct)
}

// Payment Handler Methods

func (s *Server) handleChargeWallet(c *fiber.Ctx) error {
	var req struct {
		Amount    float64 `json:"amount"`
		RequestID string  `json:"request_id"`
	}
	if err := c.BodyParser(&req); err != nil {
		return transport.SendResponse(c, fiber.StatusBadRequest, fiber.Map{"error": "Invalid request body"})
	}
	userID := c.Locals("user_id").(string)
	newBal, err := s.svcs.Payment.ChargeWallet(c.Context(), userID, req.Amount, req.RequestID)
	if err != nil {
		return transport.SendResponse(c, fiber.StatusInternalServerError, fiber.Map{"error": err.Error()})
	}
	return transport.SendResponse(c, fiber.StatusOK, fiber.Map{"success": true, "new_balance": newBal})
}

func (s *Server) handlePurchaseProduct(c *fiber.Ctx) error {
	var req struct {
		ProductID string  `json:"product_id"`
		Price     float64 `json:"price"`
		RequestID string  `json:"request_id"`
	}
	if err := c.BodyParser(&req); err != nil {
		return transport.SendResponse(c, fiber.StatusBadRequest, fiber.Map{"error": "Invalid request body"})
	}
	userID := c.Locals("user_id").(string)
	txID, err := s.svcs.Payment.PurchaseProduct(c.Context(), userID, req.ProductID, req.Price, req.RequestID)
	if err != nil {
		return transport.SendResponse(c, fiber.StatusInternalServerError, fiber.Map{"error": err.Error()})
	}
	return transport.SendResponse(c, fiber.StatusOK, fiber.Map{"success": true, "transaction_id": txID})
}

func (s *Server) registerStoreRoutes() {
	storeGroup := s.app.Group("/store", s.AuthMiddleware)

	storeGroup.Get("/items", s.handleListItems)
	storeGroup.Post("/buy", s.handleBuyItem)
	storeGroup.Get("/orders", s.handleListOrders)

	// Admin Store Management
	adminStoreGroup := s.app.Group("/admin/store", s.AuthMiddleware, s.AdminMiddleware)
	adminStoreGroup.Post("/items", s.handleAddItem)
}

// Store Handler Methods

func (s *Server) handleListItems(c *fiber.Ctx) error {
	items, err := s.svcs.Store.ListItems(c.Context())
	if err != nil {
		return transport.SendResponse(c, fiber.StatusInternalServerError, fiber.Map{"error": err.Error()})
	}
	return transport.SendResponse(c, fiber.StatusOK, fiber.Map{"items": items})
}

func (s *Server) handleBuyItem(c *fiber.Ctx) error {
	var req struct {
		ItemID   string `json:"item_id"`
		Quantity int32  `json:"quantity"`
	}
	if err := c.BodyParser(&req); err != nil {
		return transport.SendResponse(c, fiber.StatusBadRequest, fiber.Map{"error": "Invalid request body"})
	}
	userID := c.Locals("user_id").(string)
	res, err := s.svcs.Store.PurchaseItem(c.Context(), req.ItemID, req.Quantity, userID)
	if err != nil {
		return transport.SendResponse(c, fiber.StatusInternalServerError, fiber.Map{"error": err.Error()})
	}
	return transport.SendResponse(c, fiber.StatusOK, res)
}

func (s *Server) handleListOrders(c *fiber.Ctx) error {
	userID := c.Locals("user_id").(string)
	orders, err := s.svcs.Store.ListOrders(c.Context(), userID)
	if err != nil {
		return transport.SendResponse(c, fiber.StatusInternalServerError, fiber.Map{"error": err.Error()})
	}
	return transport.SendResponse(c, fiber.StatusOK, fiber.Map{"orders": orders})
}

func (s *Server) handleAddItem(c *fiber.Ctx) error {
	var req struct {
		Name        string  `json:"name"`
		Description string  `json:"description"`
		Price       float64 `json:"price"`
		Stock       int32   `json:"stock"`
	}
	if err := c.BodyParser(&req); err != nil {
		return transport.SendResponse(c, fiber.StatusBadRequest, fiber.Map{"error": "Invalid request body"})
	}
	itemID, err := s.svcs.Store.AddItem(c.Context(), req.Name, req.Description, req.Price, req.Stock)
	if err != nil {
		return transport.SendResponse(c, fiber.StatusInternalServerError, fiber.Map{"error": err.Error()})
	}
	return transport.SendResponse(c, fiber.StatusOK, fiber.Map{"success": true, "item_id": itemID})
}

func (s *Server) registerExchangeRoutes() {
	// Placeholder for Exchange REST routes if needed
}

func (s *Server) registerAdminRoutes() {
	admin := s.app.Group("/admin", s.AuthMiddleware, s.AdminMiddleware)
	admin.Get("/stats", s.handleAdminStats)

	// Cache test routes (Keep under admin or separate)
	s.app.Get("/cached-data", s.handleCachedData)
}

// Admin Handler Methods

func (s *Server) handleAdminStats(c *fiber.Ctx) error {
	return transport.SendResponse(c, fiber.StatusOK, fiber.Map{
		"message": "Welcome, Administrator!",
		"stats": fiber.Map{
			"total_users": 100,
			"revenue":     50000,
		},
	})
}

func (s *Server) handleCachedData(c *fiber.Ctx) error {
	val, err := s.cache.Get(c.Context(), "test-key", 1*time.Minute)
	if err != nil {
		return transport.SendResponse(c, fiber.StatusInternalServerError, fiber.Map{"error": err.Error()})
	}
	return transport.SendResponse(c, fiber.StatusOK, fiber.Map{"value": val})
}

func (s *Server) registerAuthRoutes() {
	authGroup := s.app.Group("/auth")

	// 1. Public Routes
	authGroup.Post("/register", s.handleRegister)
	authGroup.Post("/login", s.handleLogin)

	// 2. Protected Routes
	authGroup.Post("/logout", s.AuthMiddleware, s.handleLogout)
	authGroup.Post("/change-password", s.AuthMiddleware, s.handleChangePassword)
	authGroup.Post("/verify-email", s.handleVerifyEmail)
	authGroup.Post("/forgot-password", s.handleForgotPassword)
	authGroup.Post("/reset-password", s.handleResetPassword)
}

// Auth Handler Methods

func (s *Server) handleRegister(c *fiber.Ctx) error {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Name     string `json:"name"`
	}
	if err := c.BodyParser(&req); err != nil {
		return transport.SendResponse(c, fiber.StatusBadRequest, fiber.Map{"error": "Invalid request body"})
	}

	userID, token, err := s.svcs.Auth.Register(c.Context(), req.Email, req.Password, req.Name)
	if err != nil {
		return transport.SendResponse(c, fiber.StatusInternalServerError, fiber.Map{"error": err.Error()})
	}

	return transport.SendResponse(c, fiber.StatusOK, fiber.Map{
		"user_id": userID,
		"token":   token,
	})
}

func (s *Server) handleLogin(c *fiber.Ctx) error {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := c.BodyParser(&req); err != nil {
		return transport.SendResponse(c, fiber.StatusBadRequest, fiber.Map{"error": "Invalid request body"})
	}

	userID, token, err := s.svcs.Auth.Login(c.Context(), req.Email, req.Password)
	if err != nil {
		return transport.SendResponse(c, fiber.StatusUnauthorized, fiber.Map{"error": "Invalid email or password"})
	}

	return transport.SendResponse(c, fiber.StatusOK, fiber.Map{
		"user_id": userID,
		"token":   token,
	})
}

func (s *Server) handleLogout(c *fiber.Ctx) error {
	authHeader := c.Get("Authorization")
	token := authHeader[7:] // Already validated by middleware

	if err := s.svcs.Auth.Logout(c.Context(), token); err != nil {
		return transport.SendResponse(c, fiber.StatusInternalServerError, fiber.Map{"error": err.Error()})
	}
	return transport.SendResponse(c, fiber.StatusOK, fiber.Map{"message": "Logged out successfully"})
}

func (s *Server) handleChangePassword(c *fiber.Ctx) error {
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := c.BodyParser(&req); err != nil {
		return transport.SendResponse(c, fiber.StatusBadRequest, fiber.Map{"error": "Invalid request body"})
	}

	userID := c.Locals("user_id").(string)
	if err := s.svcs.Auth.ChangePassword(c.Context(), userID, req.CurrentPassword, req.NewPassword); err != nil {
		return transport.SendResponse(c, fiber.StatusBadRequest, fiber.Map{"error": err.Error()})
	}

	return transport.SendResponse(c, fiber.StatusOK, fiber.Map{"message": "Password updated successfully"})
}

func (s *Server) handleVerifyEmail(c *fiber.Ctx) error {
	var req struct {
		Token string `json:"token"`
	}
	if err := c.BodyParser(&req); err != nil {
		return transport.SendResponse(c, fiber.StatusBadRequest, fiber.Map{"error": "Invalid request body"})
	}
	if err := s.svcs.Auth.VerifyEmail(c.Context(), req.Token); err != nil {
		return transport.SendResponse(c, fiber.StatusBadRequest, fiber.Map{"error": err.Error()})
	}
	return transport.SendResponse(c, fiber.StatusOK, fiber.Map{"message": "Email verified successfully"})
}

func (s *Server) handleForgotPassword(c *fiber.Ctx) error {
	var req struct {
		Email string `json:"email"`
	}
	if err := c.BodyParser(&req); err != nil {
		return transport.SendResponse(c, fiber.StatusBadRequest, fiber.Map{"error": "Invalid request body"})
	}
	if err := s.svcs.Auth.ForgotPassword(c.Context(), req.Email); err != nil {
		return transport.SendResponse(c, fiber.StatusInternalServerError, fiber.Map{"error": err.Error()})
	}
	return transport.SendResponse(c, fiber.StatusOK, fiber.Map{"message": "If email exists, a reset link has been sent"})
}

func (s *Server) handleResetPassword(c *fiber.Ctx) error {
	var req struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if err := c.BodyParser(&req); err != nil {
		return transport.SendResponse(c, fiber.StatusBadRequest, fiber.Map{"error": "Invalid request body"})
	}
	if err := s.svcs.Auth.ResetPassword(c.Context(), req.Token, req.NewPassword); err != nil {
		return transport.SendResponse(c, fiber.StatusBadRequest, fiber.Map{"error": err.Error()})
	}
	return transport.SendResponse(c, fiber.StatusOK, fiber.Map{"message": "Password reset successfully"})
}

// AuthMiddleware checks for Bearer token and uses L1/L2 cache for validation
func (s *Server) AuthMiddleware(c *fiber.Ctx) error {
	authHeader := c.Get("Authorization")
	if len(authHeader) < 7 || authHeader[:7] != "Bearer " {
		return transport.SendResponse(c, fiber.StatusUnauthorized, fiber.Map{"error": "Missing or invalid Authorization header"})
	}

	token := authHeader[7:]

	// Use AuthService for validation (handles Cache + JWT Verify)
	userID, role, name, email, valid, err := s.svcs.Auth.Validate(c.Context(), token)
	if err != nil {
		observability.Error().Err(err).Str("token", token).Msg("Auth validation error")
		return transport.SendResponse(c, fiber.StatusUnauthorized, fiber.Map{"error": "Authentication failed"})
	}

	if !valid {
		return transport.SendResponse(c, fiber.StatusUnauthorized, fiber.Map{"error": "Invalid or expired token"})
	}

	// Set User Context
	c.Locals("user_id", userID)
	c.Locals("role", role)
	c.Locals("name", name)
	c.Locals("email", email)
	return c.Next()
}

// AdminMiddleware ensures only administrators can access a route
func (s *Server) AdminMiddleware(c *fiber.Ctx) error {
	role := c.Locals("role")
	if role != "admin" {
		return transport.SendResponse(c, fiber.StatusForbidden, fiber.Map{
			"error":     "Forbidden: Admin access required",
			"your_role": role,
		})
	}
	return c.Next()
}
