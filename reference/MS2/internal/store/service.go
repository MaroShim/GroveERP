package store

import "context"

type Item struct {
	ID          string
	Name        string
	Description string
	Price       float64
	Stock       int32
}

type PurchaseResult struct {
	TransactionID string
	Success       bool
	Message       string
}

type Order struct {
	ID              string  `json:"id"`
	Price           float64 `json:"price"`
	Quantity        int32   `json:"quantity"`
	ItemName        string  `json:"item_name"`
	ItemDescription string  `json:"item_description"`
	CreatedAt       string  `json:"created_at"`
}

type Service interface {
	PurchaseItem(ctx context.Context, itemID string, quantity int32, userID string) (*PurchaseResult, error)
	ListItems(ctx context.Context) ([]*Item, error)
	AddItem(ctx context.Context, name, description string, price float64, stock int32) (string, error)
	ListOrders(ctx context.Context, userID string) ([]*Order, error)
}


