package bridge_test

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	billingv1 "ms2/gen/billing/v1"
	"ms2/gen/billing/v1/billingv1connect"
	profilev1 "ms2/gen/profile/v1"
	"ms2/gen/profile/v1/profilev1connect"
	"ms2/pkg/bridge"
	"ms2/pkg/config"
)

// Mock Profile Service Handler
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
			Nickname: "MockUser",
		},
	}), nil
}

func (m *mockProfileHandler) UpdateProfile(
	ctx context.Context,
	req *connect.Request[profilev1.UpdateProfileRequest],
) (*connect.Response[profilev1.UpdateProfileResponse], error) {
	return connect.NewResponse(&profilev1.UpdateProfileResponse{
		Profile: &profilev1.Profile{
			UserId:   req.Msg.UserId,
			Nickname: req.Msg.Nickname,
			Bio:      req.Msg.Bio,
		},
	}), nil
}

// Mock Billing Service Handler
type mockBillingHandler struct {
	billingv1connect.UnimplementedBillingServiceHandler
}

func (m *mockBillingHandler) GetAccount(
	ctx context.Context,
	req *connect.Request[billingv1.GetAccountRequest],
) (*connect.Response[billingv1.GetAccountResponse], error) {
	return connect.NewResponse(&billingv1.GetAccountResponse{
		Account: &billingv1.Account{
			UserId:   req.Msg.UserId,
			Balance:  10000,
			Currency: "KRW",
		},
	}), nil
}

func (m *mockBillingHandler) Deposit(
	ctx context.Context,
	req *connect.Request[billingv1.DepositRequest],
) (*connect.Response[billingv1.DepositResponse], error) {
	return connect.NewResponse(&billingv1.DepositResponse{
		Account: &billingv1.Account{
			UserId:   req.Msg.UserId,
			Balance:  10000 + req.Msg.Amount,
			Currency: "KRW",
		},
		Transaction: &billingv1.Transaction{
			Id:     "tx-123",
			UserId: req.Msg.UserId,
			Amount: req.Msg.Amount,
			Type:   "DEPOSIT",
			Status: "COMPLETED",
		},
	}), nil
}

func TestLocalProfileBridge(t *testing.T) {
	cfg := &config.Config{
		App: config.AppConfig{Mode: config.RunModeMonolith},
	}
	handler := &mockProfileHandler{}
	profileBridge := bridge.NewProfileBridge(cfg, handler, nil)

	ctx := context.Background()
	res, err := profileBridge.GetProfile(ctx, &profilev1.GetProfileRequest{UserId: "user-1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if res.Profile.Nickname != "MockUser" {
		t.Errorf("expected nickname MockUser, got %s", res.Profile.Nickname)
	}
}

func TestLocalBillingBridge(t *testing.T) {
	cfg := &config.Config{
		App: config.AppConfig{Mode: config.RunModeMonolith},
	}
	handler := &mockBillingHandler{}
	billingBridge := bridge.NewBillingBridge(cfg, handler, nil)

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
