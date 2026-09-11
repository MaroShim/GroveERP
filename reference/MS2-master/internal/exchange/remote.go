package exchange

import (
	"context"
	"fmt"
	"net/http"

	exchangev1 "ms2/internal/gen/proto/exchange/v1"
	"ms2/internal/gen/proto/exchange/v1/exchangev1connect"
	"ms2/pkg/transport"

	"connectrpc.com/connect"
)

// RemoteService implements Exchange.Service for microservice deployment.
type RemoteService struct {
	client exchangev1connect.ExchangeServiceClient
}

func NewRemoteService(addr string) *RemoteService {
	client := exchangev1connect.NewExchangeServiceClient(
		http.DefaultClient,
		"http://"+addr,
		transport.StandardClientOptions("exchange-service")...,
	)
	return &RemoteService{client: client}
}

func (s *RemoteService) PlaceOrder(ctx context.Context, order *Order) error {
	req := connect.NewRequest(&exchangev1.PlaceOrderRequest{
		Symbol:   order.Symbol,
		Quantity: order.Quantity,
		Price:    order.Price,
		Side:     order.Side,
	})

	res, err := s.client.PlaceOrder(ctx, req)
	if err != nil {
		return fmt.Errorf("exchange remote call failed: %w", err)
	}

	order.ID = res.Msg.OrderId
	return nil
}


