package bridge

import (
	"context"
	"net/http"

	"connectrpc.com/connect"

	billingv1 "ms2/gen/billing/v1"
	"ms2/gen/billing/v1/billingv1connect"
	"ms2/pkg/config"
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
	handler billingv1connect.BillingServiceHandler
}

func NewLocalBillingBridge(handler billingv1connect.BillingServiceHandler) BillingBridge {
	return &localBillingBridge{handler: handler}
}

func (b *localBillingBridge) GetAccount(ctx context.Context, req *billingv1.GetAccountRequest) (*billingv1.GetAccountResponse, error) {
	connectReq := connect.NewRequest(req)
	res, err := b.handler.GetAccount(ctx, connectReq)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *localBillingBridge) Deposit(ctx context.Context, req *billingv1.DepositRequest) (*billingv1.DepositResponse, error) {
	connectReq := connect.NewRequest(req)
	res, err := b.handler.Deposit(ctx, connectReq)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *localBillingBridge) Withdraw(ctx context.Context, req *billingv1.WithdrawRequest) (*billingv1.WithdrawResponse, error) {
	connectReq := connect.NewRequest(req)
	res, err := b.handler.Withdraw(ctx, connectReq)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *localBillingBridge) GetTransactions(ctx context.Context, req *billingv1.GetTransactionsRequest) (*billingv1.GetTransactionsResponse, error) {
	connectReq := connect.NewRequest(req)
	res, err := b.handler.GetTransactions(ctx, connectReq)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// Remote Connect-RPC Bridge (Microservice 모드용)
type remoteBillingBridge struct {
	client billingv1connect.BillingServiceClient
}

func NewRemoteBillingBridge(httpClient connect.HTTPClient, baseURL string) BillingBridge {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	client := billingv1connect.NewBillingServiceClient(httpClient, baseURL)
	return &remoteBillingBridge{client: client}
}

func (b *remoteBillingBridge) GetAccount(ctx context.Context, req *billingv1.GetAccountRequest) (*billingv1.GetAccountResponse, error) {
	res, err := b.client.GetAccount(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *remoteBillingBridge) Deposit(ctx context.Context, req *billingv1.DepositRequest) (*billingv1.DepositResponse, error) {
	res, err := b.client.Deposit(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *remoteBillingBridge) Withdraw(ctx context.Context, req *billingv1.WithdrawRequest) (*billingv1.WithdrawResponse, error) {
	res, err := b.client.Withdraw(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *remoteBillingBridge) GetTransactions(ctx context.Context, req *billingv1.GetTransactionsRequest) (*billingv1.GetTransactionsResponse, error) {
	res, err := b.client.GetTransactions(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// NewBillingBridge Config 모드에 따라 Local 또는 Remote Bridge 생성
func NewBillingBridge(
	cfg *config.Config,
	localHandler billingv1connect.BillingServiceHandler,
	httpClient connect.HTTPClient,
) BillingBridge {
	if cfg.App.Mode == config.RunModeMonolith && localHandler != nil {
		return NewLocalBillingBridge(localHandler)
	}
	return NewRemoteBillingBridge(httpClient, cfg.Services.BillingURL)
}
