package bridge

import (
	"context"
	"fmt"

	billingv1 "ms2/kitex_gen/billing/v1"
	"ms2/kitex_gen/billing/v1/billingservice"
	"ms2/pkg/config"
	"ms2/pkg/transport"
)

// BillingBridge Gateway 및 타 서비스에서 Billing 서비스에 접근하는 인터페이스
type BillingBridge interface {
	GetAccount(ctx context.Context, req *billingv1.GetAccountRequest) (*billingv1.GetAccountResponse, error)
	Deposit(ctx context.Context, req *billingv1.DepositRequest) (*billingv1.DepositResponse, error)
	Withdraw(ctx context.Context, req *billingv1.WithdrawRequest) (*billingv1.WithdrawResponse, error)
	GetTransactions(ctx context.Context, req *billingv1.GetTransactionsRequest) (*billingv1.GetTransactionsResponse, error)
}

// In-Memory Direct Bridge (Monolith 모드용)
type localBillingBridge struct {
	service billingv1.BillingService
}

func NewLocalBillingBridge(service billingv1.BillingService) BillingBridge {
	return &localBillingBridge{service: service}
}

func (b *localBillingBridge) GetAccount(ctx context.Context, req *billingv1.GetAccountRequest) (*billingv1.GetAccountResponse, error) {
	return b.service.GetAccount(ctx, req)
}

func (b *localBillingBridge) Deposit(ctx context.Context, req *billingv1.DepositRequest) (*billingv1.DepositResponse, error) {
	return b.service.Deposit(ctx, req)
}

func (b *localBillingBridge) Withdraw(ctx context.Context, req *billingv1.WithdrawRequest) (*billingv1.WithdrawResponse, error) {
	return b.service.Withdraw(ctx, req)
}

func (b *localBillingBridge) GetTransactions(ctx context.Context, req *billingv1.GetTransactionsRequest) (*billingv1.GetTransactionsResponse, error) {
	return b.service.GetTransactions(ctx, req)
}

// Remote Kitex RPC Bridge (Microservice 모드용 - shmipc/UDS 지원)
type remoteBillingBridge struct {
	client billingservice.Client
}

func NewRemoteBillingBridge(targetAddr string) (BillingBridge, error) {
	cliOpt := transport.GetClientOption("billing-service", targetAddr)
	cli, err := billingservice.NewClient("billing-service", cliOpt)
	if err != nil {
		return nil, fmt.Errorf("failed to create kitex billing client: %w", err)
	}
	return &remoteBillingBridge{client: cli}, nil
}

func (b *remoteBillingBridge) GetAccount(ctx context.Context, req *billingv1.GetAccountRequest) (*billingv1.GetAccountResponse, error) {
	return b.client.GetAccount(ctx, req)
}

func (b *remoteBillingBridge) Deposit(ctx context.Context, req *billingv1.DepositRequest) (*billingv1.DepositResponse, error) {
	return b.client.Deposit(ctx, req)
}

func (b *remoteBillingBridge) Withdraw(ctx context.Context, req *billingv1.WithdrawRequest) (*billingv1.WithdrawResponse, error) {
	return b.client.Withdraw(ctx, req)
}

func (b *remoteBillingBridge) GetTransactions(ctx context.Context, req *billingv1.GetTransactionsRequest) (*billingv1.GetTransactionsResponse, error) {
	return b.client.GetTransactions(ctx, req)
}

// NewBillingBridge Config 모드에 따라 Local 또는 Remote Bridge 생성
func NewBillingBridge(
	cfg *config.Config,
	localService billingv1.BillingService,
) (BillingBridge, error) {
	if cfg.App.Mode == config.RunModeMonolith && localService != nil {
		return NewLocalBillingBridge(localService), nil
	}
	return NewRemoteBillingBridge(cfg.Services.BillingURL)
}
