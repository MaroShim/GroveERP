package payment

import (
	"context"
	"database/sql"
	"fmt"
	eventsv1 "ms2/internal/gen/proto/events/v1"
	"ms2/infrastructure/postgres"
	"ms2/pkg/events"
	"time"

	"github.com/google/uuid"
	"github.com/redis/rueidis"
)

// LocalService implements payment.Service for monolithic deployment.
type LocalService struct {
	db      *sql.DB
	queries *db.Queries
	client  rueidis.Client
	bus     events.EventBus
}

func NewLocalService(dbConn *sql.DB, client rueidis.Client, bus events.EventBus) *LocalService {
	return &LocalService{
		db:      dbConn,
		queries: db.New(dbConn),
		client:  client,
		bus:     bus,
	}
}

func (s *LocalService) ProcessPayment(ctx context.Context, userID string, requestID string, amount float64) error {
	key := fmt.Sprintf("payment:idempotency:%s", requestID)

	cmd := s.client.B().Set().Key(key).Value("processing").Nx().Ex(5 * time.Minute).Build()
	err := s.client.Do(ctx, cmd).Error()
	if err != nil {
		if rueidis.IsRedisNil(err) {
			return fmt.Errorf("duplicate request detected: %s", requestID)
		}
		return fmt.Errorf("failed to check idempotency: %w", err)
	}

	fmt.Printf("[Local Payment] Processing payment: amount=%.2f, req=%s, user=%s\n", amount, requestID, userID)

	// Record payment in database using sqlc
	uID, err := uuid.Parse(userID)
	if err != nil {
		return fmt.Errorf("invalid userID: %w", err)
	}

	_, err = s.queries.CreatePayment(ctx, db.CreatePaymentParams{
		ID:        uuid.New(),
		UserID:    uID,
		Amount:    fmt.Sprintf("%.2f", amount),
		RequestID: requestID,
		Status:    "SUCCESS",
	})
	if err != nil {
		return fmt.Errorf("failed to record payment in DB: %w", err)
	}

	// Publish event using new package name
	event := &eventsv1.PaymentSucceeded{
		RequestId: requestID,
		Amount:    amount,
		Timestamp: time.Now().Unix(),
	}
	if err := s.bus.Publish(ctx, events.TopicBilling, event); err != nil { // Topic might need rename later
		fmt.Printf("Failed to publish payment event: %v\n", err)
	}

	return nil
}

func (s *LocalService) ChargeWallet(ctx context.Context, userID string, amount float64, requestID string) (float64, error) {
	uID, err := uuid.Parse(userID)
	if err != nil {
		return 0, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	qtx := s.queries.WithTx(tx)

	// 1. Ensure wallet exists
	_, err = qtx.GetWalletBalance(ctx, uID)
	if err != nil {
		if err == sql.ErrNoRows {
			_ = qtx.CreateWallet(ctx, db.CreateWalletParams{UserID: uID, Balance: "0.00"})
		} else {
			return 0, err
		}
	}

	// 2. Update Balance
	amountStr := fmt.Sprintf("%.2f", amount)
	err = qtx.UpdateWalletBalance(ctx, db.UpdateWalletBalanceParams{
		UserID:  uID,
		Balance: amountStr,
	})
	if err != nil {
		return 0, err
	}

	// 3. Record Transaction
	txID := uuid.New()
	err = qtx.CreateWalletTransaction(ctx, db.CreateWalletTransactionParams{
		ID:              txID,
		UserID:          uID,
		Amount:          amountStr,
		TransactionType: "charge",
		RequestID:       requestID,
	})
	if err != nil {
		return 0, err
	}

	// 4. Get New Balance
	newBalance, err := qtx.GetWalletBalance(ctx, uID)
	if err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}

	fnb := 0.0
	fmt.Sscanf(newBalance, "%f", &fnb)

	return fnb, nil
}

func (s *LocalService) PurchaseProduct(ctx context.Context, userID string, productID string, price float64, requestID string) (string, error) {
	uID, err := uuid.Parse(userID)
	if err != nil {
		return "", err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	qtx := s.queries.WithTx(tx)

	// 1. Check Balance
	balanceStr, err := qtx.GetWalletBalance(ctx, uID)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", fmt.Errorf("wallet not found, please charge first")
		}
		return "", err
	}

	var balance float64
	fmt.Sscanf(balanceStr, "%f", &balance)

	if balance < price {
		return "", fmt.Errorf("insufficient balance: current=%.2f, required=%.2f", balance, price)
	}

	// 2. Deduct Balance
	priceStr := fmt.Sprintf("-%.2f", price)
	err = qtx.UpdateWalletBalance(ctx, db.UpdateWalletBalanceParams{
		UserID:  uID,
		Balance: priceStr,
	})
	if err != nil {
		return "", err
	}

	// 3. Record Transaction
	txID := uuid.New()
	err = qtx.CreateWalletTransaction(ctx, db.CreateWalletTransactionParams{
		ID:              txID,
		UserID:          uID,
		Amount:          fmt.Sprintf("%.2f", price),
		TransactionType: "purchase",
		RequestID:       requestID,
	})
	if err != nil {
		return "", err
	}

	if err := tx.Commit(); err != nil {
		return "", err
	}

	return txID.String(), nil
}


