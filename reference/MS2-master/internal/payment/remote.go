package payment

import (
	"context"
	"fmt"
	"net/http"

	paymentv1 "ms2/internal/gen/proto/payment/v1"
	"ms2/internal/gen/proto/payment/v1/paymentv1connect"
	"ms2/pkg/transport"

	"connectrpc.com/connect"
)

// RemoteService implements payment.Service for microservice deployment.
type RemoteService struct {
	client paymentv1connect.PaymentServiceClient
}

func NewRemoteService(addr string) *RemoteService {
	client := paymentv1connect.NewPaymentServiceClient(
		http.DefaultClient,
		"http://"+addr,
		transport.StandardClientOptions("payment-service")...,
	)
	return &RemoteService{client: client}
}

func (s *RemoteService) ProcessPayment(ctx context.Context, userID string, requestID string, amount float64) error {
	req := connect.NewRequest(&paymentv1.ProcessPaymentRequest{
		RequestId: requestID,
		Amount:    amount,
		UserId:    userID,
	})

	_, err := s.client.ProcessPayment(ctx, req)
	if err != nil {
		return fmt.Errorf("billing remote call failed: %w", err)
	}

	return nil
}

func (s *RemoteService) ChargeWallet(ctx context.Context, userID string, amount float64, requestID string) (float64, error) {
	req := connect.NewRequest(&paymentv1.ChargeWalletRequest{
		UserId:    userID,
		Amount:    amount,
		RequestId: requestID,
	})

	res, err := s.client.ChargeWallet(ctx, req)
	if err != nil {
		return 0, fmt.Errorf("billing remote charge failed: %w", err)
	}

	return res.Msg.NewBalance, nil
}

func (s *RemoteService) PurchaseProduct(ctx context.Context, userID string, productID string, price float64, requestID string) (string, error) {
	req := connect.NewRequest(&paymentv1.PurchaseProductRequest{
		UserId:    userID,
		ProductId: productID,
		Price:     price,
		RequestId: requestID,
	})

	res, err := s.client.PurchaseProduct(ctx, req)
	if err != nil {
		return "", fmt.Errorf("billing remote purchase failed: %w", err)
	}

	return res.Msg.TransactionId, nil
}


