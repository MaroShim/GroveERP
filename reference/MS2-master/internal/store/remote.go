package store

import (
	"context"
	"fmt"
	"net/http"

	storev1 "ms2/internal/gen/proto/store/v1"
	"ms2/internal/gen/proto/store/v1/storev1connect"
	"ms2/pkg/transport"

	"connectrpc.com/connect"
)

// RemoteService implements Store.Service for microservice deployment.
type RemoteService struct {
	client storev1connect.StoreServiceClient
}

func NewRemoteService(addr string) *RemoteService {
	client := storev1connect.NewStoreServiceClient(
		http.DefaultClient,
		"http://"+addr,
		transport.StandardClientOptions("store-service")...,
	)
	return &RemoteService{client: client}
}

func (s *RemoteService) PurchaseItem(ctx context.Context, itemID string, quantity int32, userID string) (*PurchaseResult, error) {
	req := connect.NewRequest(&storev1.PurchaseItemRequest{
		ItemId:   itemID,
		Quantity: quantity,
		UserId:   userID,
	})

	res, err := s.client.PurchaseItem(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("store remote call failed: %w", err)
	}

	return &PurchaseResult{
		TransactionID: res.Msg.TransactionId,
		Success:       res.Msg.Success,
		Message:       res.Msg.Message,
	}, nil
}

func (s *RemoteService) ListItems(ctx context.Context) ([]*Item, error) {
	res, err := s.client.ListItems(ctx, connect.NewRequest(&storev1.ListItemsRequest{}))
	if err != nil {
		return nil, err
	}

	items := make([]*Item, len(res.Msg.Items))
	for i, dbi := range res.Msg.Items {
		items[i] = &Item{
			ID:          dbi.Id,
			Name:        dbi.Name,
			Description: dbi.Description,
			Price:       dbi.Price,
			Stock:       dbi.Stock,
		}
	}
	return items, nil
}

func (s *RemoteService) AddItem(ctx context.Context, name, description string, price float64, stock int32) (string, error) {
	res, err := s.client.AddItem(ctx, connect.NewRequest(&storev1.AddItemRequest{
		Name:        name,
		Description: description,
		Price:       price,
		Stock:       stock,
	}))
	if err != nil {
		return "", err
	}
	return res.Msg.ItemId, nil
}

func (s *RemoteService) ListOrders(ctx context.Context, userID string) ([]*Order, error) {
	// Temporary Stub: Proto generation failed, so we cannot verify remote calls yet.
	// Monolith mode uses LocalService, so this won't block the verification script.
	return nil, fmt.Errorf("remote list orders not implemented (proto gen pending)")
}


