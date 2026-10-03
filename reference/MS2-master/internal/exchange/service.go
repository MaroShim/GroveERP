package exchange

import (
	"context"
	"time"
)

// Order represents a buy or sell order.
type Order struct {
	ID                string    `json:"id"`
	UserID            string    `json:"user_id"`
	Symbol            string    `json:"symbol"`
	Quantity          float64   `json:"quantity"`
	RemainingQuantity float64   `json:"remaining_quantity"`
	Price             float64   `json:"price"`
	Side              string    `json:"side"` // BUY or SELL
	CreatedAt         time.Time `json:"created_at"`
}

// Service defines the interface for exchange operations.
type Service interface {
	PlaceOrder(ctx context.Context, order *Order) error
}
