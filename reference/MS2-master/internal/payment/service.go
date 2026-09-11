package payment

import (
	"context"
)

type Service interface {
	ProcessPayment(ctx context.Context, userID string, requestID string, amount float64) error
	ChargeWallet(ctx context.Context, userID string, amount float64, requestID string) (float64, error)
	PurchaseProduct(ctx context.Context, userID string, productID string, price float64, requestID string) (string, error)
}


