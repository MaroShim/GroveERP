package gateway_test

import (
	"bytes"
	"context"
	"net/http"
	"testing"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/ut"

	"ms2/internal/gateway"
	billingv1 "ms2/kitex_gen/billing/v1"
	profilev1 "ms2/kitex_gen/profile/v1"
	"ms2/pkg/bridge"
	"ms2/pkg/config"
)

type mockProfileService struct{}

func (m *mockProfileService) GetProfile(ctx context.Context, req *profilev1.GetProfileRequest) (*profilev1.GetProfileResponse, error) {
	return &profilev1.GetProfileResponse{
		Profile: &profilev1.Profile{
			UserId:   req.UserId,
			Nickname: "Tester",
			Bio:      "Hello MS2-byte",
		},
	}, nil
}

func (m *mockProfileService) UpdateProfile(ctx context.Context, req *profilev1.UpdateProfileRequest) (*profilev1.UpdateProfileResponse, error) {
	return &profilev1.UpdateProfileResponse{
		Profile: &profilev1.Profile{
			UserId:   req.UserId,
			Nickname: req.Nickname,
			Bio:      req.Bio,
		},
	}, nil
}

type mockBillingService struct{}

func (m *mockBillingService) GetAccount(ctx context.Context, req *billingv1.GetAccountRequest) (*billingv1.GetAccountResponse, error) {
	return &billingv1.GetAccountResponse{
		Account: &billingv1.Account{
			UserId:   req.UserId,
			Balance:  10000,
			Currency: "KRW",
		},
	}, nil
}

func (m *mockBillingService) Deposit(ctx context.Context, req *billingv1.DepositRequest) (*billingv1.DepositResponse, error) {
	return &billingv1.DepositResponse{
		Account: &billingv1.Account{
			UserId:   req.UserId,
			Balance:  10000 + req.Amount,
			Currency: "KRW",
		},
		Transaction: &billingv1.Transaction{
			Id:     "tx-001",
			UserId: req.UserId,
			Amount: req.Amount,
			Type:   "DEPOSIT",
			Status: "COMPLETED",
		},
	}, nil
}

func (m *mockBillingService) Withdraw(ctx context.Context, req *billingv1.WithdrawRequest) (*billingv1.WithdrawResponse, error) {
	return &billingv1.WithdrawResponse{
		Account: &billingv1.Account{
			UserId:   req.UserId,
			Balance:  10000 - req.Amount,
			Currency: "KRW",
		},
	}, nil
}

func (m *mockBillingService) GetTransactions(ctx context.Context, req *billingv1.GetTransactionsRequest) (*billingv1.GetTransactionsResponse, error) {
	return &billingv1.GetTransactionsResponse{
		Transactions: []*billingv1.Transaction{},
	}, nil
}

func TestHertzGatewayHealth(t *testing.T) {
	cfg := &config.Config{
		App: config.AppConfig{
			Mode:     config.RunModeMonolith,
			HTTPPort: 8080,
		},
	}

	profileBridge := bridge.NewLocalProfileBridge(&mockProfileService{})
	billingBridge := bridge.NewLocalBillingBridge(&mockBillingService{})

	authHandler := gateway.NewAuthHandler(nil, nil, nil)
	server := gateway.NewServer(cfg, authHandler, profileBridge, billingBridge)

	// 1. GET /api/v1/health via Hertz ut
	w := ut.PerformRequest(server.Hertz().Engine, "GET", "/api/v1/health", nil)
	resp := w.Result()

	if resp.StatusCode() != http.StatusOK {
		t.Errorf("expected status 200, got %d", resp.StatusCode())
	}

	var body map[string]any
	_ = sonic.Unmarshal(resp.Body(), &body)
	if body["status"] != "ok" || body["engine"] != "Hertz" {
		t.Errorf("expected ok & Hertz, got %v", body)
	}
}

func TestHertzGatewayAuthRequired(t *testing.T) {
	cfg := &config.Config{
		App: config.AppConfig{
			Mode:     config.RunModeMonolith,
			HTTPPort: 8080,
		},
	}

	profileBridge := bridge.NewLocalProfileBridge(&mockProfileService{})
	billingBridge := bridge.NewLocalBillingBridge(&mockBillingService{})

	authHandler := gateway.NewAuthHandler(nil, nil, nil)
	server := gateway.NewServer(cfg, authHandler, profileBridge, billingBridge)

	depositPayload := map[string]any{"amount": 25000}
	bodyBytes, _ := sonic.Marshal(depositPayload)

	// POST /api/v1/billing/deposit without token -> 401
	w := ut.PerformRequest(server.Hertz().Engine, "POST", "/api/v1/billing/deposit",
		&ut.Body{Body: bytes.NewReader(bodyBytes), Len: len(bodyBytes)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
	)
	resp := w.Result()

	if resp.StatusCode() != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized for missing auth header, got %d", resp.StatusCode())
	}
}
