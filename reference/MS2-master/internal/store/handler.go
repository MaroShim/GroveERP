package store

import (
	"context"
	storev1 "ms2/internal/gen/proto/store/v1"
	"ms2/internal/gen/proto/store/v1/storev1connect"
	"net/http"

	"connectrpc.com/connect"
)

// NewHandler creates a Connect RPC handler for the store service.
func NewHandler(svc Service) (string, http.Handler) {
	return storev1connect.NewStoreServiceHandler(&connectAdapter{svc})
}

type connectAdapter struct {
	svc Service
}

func (s *connectAdapter) PurchaseItem(ctx context.Context, req *connect.Request[storev1.PurchaseItemRequest]) (*connect.Response[storev1.PurchaseItemResponse], error) {
	res, err := s.svc.PurchaseItem(ctx, req.Msg.ItemId, req.Msg.Quantity, req.Msg.UserId)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&storev1.PurchaseItemResponse{
		TransactionId: res.TransactionID,
		Success:       res.Success,
		Message:       res.Message,
	}), nil
}

func (s *connectAdapter) ListItems(ctx context.Context, req *connect.Request[storev1.ListItemsRequest]) (*connect.Response[storev1.ListItemsResponse], error) {
	items, err := s.svc.ListItems(ctx)
	if err != nil {
		return nil, err
	}

	protoItems := make([]*storev1.StoreItem, len(items))
	for i, itm := range items {
		protoItems[i] = &storev1.StoreItem{
			Id:          itm.ID,
			Name:        itm.Name,
			Description: itm.Description,
			Price:       itm.Price,
			Stock:       itm.Stock,
		}
	}

	return connect.NewResponse(&storev1.ListItemsResponse{
		Items: protoItems,
	}), nil
}

func (s *connectAdapter) AddItem(ctx context.Context, req *connect.Request[storev1.AddItemRequest]) (*connect.Response[storev1.AddItemResponse], error) {
	itemID, err := s.svc.AddItem(ctx, req.Msg.Name, req.Msg.Description, req.Msg.Price, req.Msg.Stock)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&storev1.AddItemResponse{
		ItemId:  itemID,
		Success: true,
	}), nil
}

func (s *connectAdapter) ListOrders(ctx context.Context, req *connect.Request[storev1.ListOrdersRequest]) (*connect.Response[storev1.ListOrdersResponse], error) {
	orders, err := s.svc.ListOrders(ctx, req.Msg.UserId)
	if err != nil {
		return nil, err
	}

	protoOrders := make([]*storev1.Order, len(orders))
	for i, o := range orders {
		protoOrders[i] = &storev1.Order{
			Id:              o.ID,
			Price:           o.Price,
			Quantity:        o.Quantity,
			ItemName:        o.ItemName,
			ItemDescription: o.ItemDescription,
			CreatedAt:       o.CreatedAt,
		}
	}

	return connect.NewResponse(&storev1.ListOrdersResponse{
		Orders: protoOrders,
	}), nil
}


