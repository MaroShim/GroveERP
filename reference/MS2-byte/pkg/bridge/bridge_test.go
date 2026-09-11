package bridge_test

import (
	"context"
	"testing"

	billingv1 "ms2/kitex_gen/billing/v1"
	profilev1 "ms2/kitex_gen/profile/v1"
	"ms2/pkg/bridge"
	"ms2/pkg/config"
)

// Mock Profile Service
type mockProfileService struct{}

func (m *mockProfileService) GetProfile(ctx context.Context, req *profilev1.GetProfileRequest) (*profilev1.GetProfileResponse, error) {
	return &profilev1.GetProfileResponse{
		Profile: &profilev1.Profile{
			UserId:   req.UserId,
			Nickname: "ByteUser",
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

// Mock Billing Service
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
			Id:     "tx-123",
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

func TestLocalProfileBridge(t *testing.T) {
	cfg := &config.Config{
		App: config.AppConfig{Mode: config.RunModeMonolith},
	}
	svc := &mockProfileService{}
	profileBridge, err := bridge.NewProfileBridge(cfg, svc)
	if err != nil {
		t.Fatalf("failed to create bridge: %v", err)
	}

	ctx := context.Background()
	res, err := profileBridge.GetProfile(ctx, &profilev1.GetProfileRequest{UserId: "user-1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if res.Profile.Nickname != "ByteUser" {
		t.Errorf("expected nickname ByteUser, got %s", res.Profile.Nickname)
	}
}

func TestLocalBillingBridge(t *testing.T) {
	cfg := &config.Config{
		App: config.AppConfig{Mode: config.RunModeMonolith},
	}
	svc := &mockBillingService{}
	billingBridge, err := bridge.NewBillingBridge(cfg, svc)
	if err != nil {
		t.Fatalf("failed to create bridge: %v", err)
	}

	ctx := context.Background()
	res, err := billingBridge.Deposit(ctx, &billingv1.DepositRequest{
		UserId: "user-1",
		Amount: 5000,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if res.Account.Balance != 15000 {
		t.Errorf("expected balance 15000, got %d", res.Account.Balance)
	}
}
