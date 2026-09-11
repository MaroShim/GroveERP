package gateway_test

import (
	"bytes"
	"context"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/bytedance/sonic"

	billingv1 "ms2/gen/billing/v1"
	"ms2/gen/billing/v1/billingv1connect"
	profilev1 "ms2/gen/profile/v1"
	"ms2/gen/profile/v1/profilev1connect"
	"ms2/internal/gateway"
	"ms2/pkg/bridge"
	"ms2/pkg/config"
)

type mockProfileHandler struct {
	profilev1connect.UnimplementedProfileServiceHandler
}

func (m *mockProfileHandler) GetProfile(
	ctx context.Context,
	req *connect.Request[profilev1.GetProfileRequest],
) (*connect.Response[profilev1.GetProfileResponse], error) {
	return connect.NewResponse(&profilev1.GetProfileResponse{
		Profile: &profilev1.Profile{
			UserId:   req.Msg.UserId,
			Nickname: "Tester",
			Bio:      "Hello MS2",
		},
	}), nil
}

type mockBillingHandler struct {
	billingv1connect.UnimplementedBillingServiceHandler
}

func (m *mockBillingHandler) Deposit(
	ctx context.Context,
	req *connect.Request[billingv1.DepositRequest],
) (*connect.Response[billingv1.DepositResponse], error) {
	return connect.NewResponse(&billingv1.DepositResponse{
		Account: &billingv1.Account{
			UserId:   req.Msg.UserId,
			Balance:  req.Msg.Amount,
			Currency: "KRW",
		},
		Transaction: &billingv1.Transaction{
			Id:     "tx-001",
			UserId: req.Msg.UserId,
			Amount: req.Msg.Amount,
			Type:   "DEPOSIT",
			Status: "COMPLETED",
		},
	}), nil
}

// MockCache (단순 인메모리)
type mockCache struct {
	data map[string]any
}

func (m *mockCache) Get(ctx context.Context, key string, dest any) (bool, error) {
	val, ok := m.data[key]
	if !ok {
		return false, nil
	}
	bytes, _ := sonic.Marshal(val)
	_ = sonic.Unmarshal(bytes, dest)
	return true, nil
}

func (m *mockCache) Set(ctx context.Context, key string, val any, _ any) error {
	m.data[key] = val
	return nil
}

func (m *mockCache) Delete(ctx context.Context, key string) error {
	delete(m.data, key)
	return nil
}

func TestGatewayHealthAndRouting(t *testing.T) {
	cfg := &config.Config{
		App: config.AppConfig{
			Mode:     config.RunModeMonolith,
			HTTPPort: 8080,
		},
	}

	profileBridge := bridge.NewLocalProfileBridge(&mockProfileHandler{})
	billingBridge := bridge.NewLocalBillingBridge(&mockBillingHandler{})

	authHandler := gateway.NewAuthHandler(nil, nil, nil)
	server := gateway.NewServer(cfg, authHandler, profileBridge, billingBridge)

	// 1. GET /api/v1/health
	req := httptest.NewRequest("GET", "/api/v1/health", nil)
	resp, err := server.Test(req)
	if err != nil {
		t.Fatalf("failed to perform health request: %v", err)
	}

	if resp.StatusCode != 200 {
		t.Errorf("expected status 200, got %d", resp.StatusCode)
	}

	var body map[string]any
	_ = sonic.ConfigDefault.NewDecoder(resp.Body).Decode(&body)
	if body["status"] != "ok" {
		t.Errorf("expected status ok, got %v", body["status"])
	}
}

func TestGatewayDepositWithMockSession(t *testing.T) {
	cfg := &config.Config{
		App: config.AppConfig{
			Mode:     config.RunModeMonolith,
			HTTPPort: 8080,
		},
	}

	billingBridge := bridge.NewLocalBillingBridge(&mockBillingHandler{})
	profileBridge := bridge.NewLocalProfileBridge(&mockProfileHandler{})

	mockCacheInst := &mockCache{data: make(map[string]any)}
	mockCacheInst.data["token:valid-token"] = gateway.SessionUser{
		UserID: "user-123",
		Email:  "test@example.com",
		Role:   "user",
	}

	authHandler := gateway.NewAuthHandler(nil, nil, nil) // Middleware uses c.Locals or Token
	server := gateway.NewServer(cfg, authHandler, profileBridge, billingBridge)

	// POST /api/v1/billing/deposit
	depositPayload := map[string]any{
		"amount": 25000,
	}
	bodyBytes, _ := sonic.Marshal(depositPayload)

	req := httptest.NewRequest("POST", "/api/v1/billing/deposit", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	// 인증 헤더 없이 호출 시 401
	resp, _ := server.Test(req)
	if resp.StatusCode != 401 {
		t.Errorf("expected 401 Unauthorized for missing auth header, got %d", resp.StatusCode)
	}
}
