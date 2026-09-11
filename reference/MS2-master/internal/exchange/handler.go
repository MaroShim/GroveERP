package exchange

import (
	"context"
	exchangev1 "ms2/internal/gen/proto/exchange/v1"
	"ms2/internal/gen/proto/exchange/v1/exchangev1connect"
	"net/http"

	"connectrpc.com/connect"
)

// NewHandler creates a Connect RPC handler for the exchange service.
func NewHandler(svc Service) (string, http.Handler) {
	return exchangev1connect.NewExchangeServiceHandler(&connectAdapter{svc})
}

type connectAdapter struct {
	svc Service
}

func (s *connectAdapter) PlaceOrder(ctx context.Context, req *connect.Request[exchangev1.PlaceOrderRequest]) (*connect.Response[exchangev1.PlaceOrderResponse], error) {
	order := &Order{
		Symbol:   req.Msg.Symbol,
		Quantity: req.Msg.Quantity,
		Price:    req.Msg.Price,
		Side:     req.Msg.Side,
	}
	err := s.svc.PlaceOrder(ctx, order)
	return connect.NewResponse(&exchangev1.PlaceOrderResponse{
		OrderId: order.ID,
		Status:  "PLACED",
	}), err
}


