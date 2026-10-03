package payment

import (
	"context"
	paymentv1 "ms2/internal/gen/proto/payment/v1"
	"ms2/internal/gen/proto/payment/v1/paymentv1connect"
	"net/http"

	"connectrpc.com/connect"
)

// NewHandler creates a Connect RPC handler for the billing service.
func NewHandler(svc Service) (string, http.Handler) {
	return paymentv1connect.NewPaymentServiceHandler(&connectAdapter{svc})
}

type connectAdapter struct {
	svc Service
}

func (s *connectAdapter) ProcessPayment(ctx context.Context, req *connect.Request[paymentv1.ProcessPaymentRequest]) (*connect.Response[paymentv1.ProcessPaymentResponse], error) {
	err := s.svc.ProcessPayment(ctx, req.Msg.UserId, req.Msg.RequestId, req.Msg.Amount)
	return connect.NewResponse(&paymentv1.ProcessPaymentResponse{
		Success: err == nil,
	}), err
}

func (s *connectAdapter) ChargeWallet(ctx context.Context, req *connect.Request[paymentv1.ChargeWalletRequest]) (*connect.Response[paymentv1.ChargeWalletResponse], error) {
	bal, err := s.svc.ChargeWallet(ctx, req.Msg.UserId, req.Msg.Amount, req.Msg.RequestId)
	return connect.NewResponse(&paymentv1.ChargeWalletResponse{
		Success:    err == nil,
		NewBalance: bal,
	}), err
}

func (s *connectAdapter) PurchaseProduct(ctx context.Context, req *connect.Request[paymentv1.PurchaseProductRequest]) (*connect.Response[paymentv1.PurchaseProductResponse], error) {
	tx, err := s.svc.PurchaseProduct(ctx, req.Msg.UserId, req.Msg.ProductId, req.Msg.Price, req.Msg.RequestId)
	return connect.NewResponse(&paymentv1.PurchaseProductResponse{
		Success:       err == nil,
		TransactionId: tx,
	}), err
}


