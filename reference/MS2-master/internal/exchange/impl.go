package exchange

import (
	"context"
	"database/sql"
	"fmt"
	db "ms2/infrastructure/postgres"
	"ms2/internal/payment"
	"time"

	"github.com/google/uuid"
)

// LocalService implements Exchange.Service for monolithic deployment.
type LocalService struct {
	db      *sql.DB
	queries *db.Queries
	book    *OrderBook
	paySvc  payment.Service
}

func NewLocalService(sqlDB *sql.DB, paySvc payment.Service) *LocalService {
	return &LocalService{
		db:      sqlDB,
		queries: db.New(sqlDB),
		book:    NewOrderBook(),
		paySvc:  paySvc,
	}
}

func (s *LocalService) PlaceOrder(ctx context.Context, order *Order) error {
	if order.ID == "" {
		order.ID = uuid.New().String()
	}
	if order.CreatedAt.IsZero() {
		order.CreatedAt = time.Now()
	}
	if order.RemainingQuantity == 0 {
		order.RemainingQuantity = order.Quantity
	}

	uID, _ := uuid.Parse(order.UserID)
	oID, _ := uuid.Parse(order.ID)

	// 1. Save order to DB
	_, err := s.queries.CreateExchangeOrder(ctx, db.CreateExchangeOrderParams{
		ID:        oID,
		UserID:    uID,
		Symbol:    order.Symbol,
		Quantity:  fmt.Sprintf("%.8f", order.Quantity),
		Price:     fmt.Sprintf("%.2f", order.Price),
		Side:      order.Side,
		Status:    "OPEN",
		CreatedAt: sql.NullTime{Time: order.CreatedAt, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("failed to save order to DB: %w", err)
	}

	fmt.Printf("[Local Exchange] Placing %s order: %s, Qty: %.2f, Price: %.2f\n",
		order.Side, order.Symbol, order.Quantity, order.Price)

	trades := s.book.AddOrder(order)

	for _, t := range trades {
		fmt.Printf("[Local Exchange] TRADE EXECUTED: %s, Qty: %.2f @ %.2f (Buyer: %s, Seller: %s)\n",
			t.Symbol, t.Quantity, t.Price, t.BuyerID, t.SellerID)

		if err := s.settleTrade(ctx, t); err != nil {
			fmt.Printf("[Local Exchange] SETTLEMENT FAILED: %v\n", err)
			// In a real system, we might need a compensation mechanism
		}
	}

	// 2. Update order status in DB
	finalStatus := "OPEN"
	if order.RemainingQuantity <= 0 {
		finalStatus = "FILLED"
	} else if order.RemainingQuantity < order.Quantity {
		finalStatus = "PARTIAL"
	}

	err = s.queries.UpdateExchangeOrderStatus(ctx, db.UpdateExchangeOrderStatusParams{
		ID:       oID,
		Status:   finalStatus,
		Quantity: fmt.Sprintf("%.8f", order.RemainingQuantity),
	})

	return err
}

func (s *LocalService) settleTrade(ctx context.Context, t *Trade) error {
	// 1. Record trade in DB
	buyerID, _ := uuid.Parse(t.BuyerID)
	sellerID, _ := uuid.Parse(t.SellerID)
	buyOrderID, _ := uuid.Parse(t.BuyOrderID)
	sellOrderID, _ := uuid.Parse(t.SellOrderID)

	_, err := s.queries.CreateExchangeTrade(ctx, db.CreateExchangeTradeParams{
		ID:          uuid.New(),
		Symbol:      t.Symbol,
		Price:       fmt.Sprintf("%.2f", t.Price),
		Quantity:    fmt.Sprintf("%.8f", t.Quantity),
		BuyerID:     buyerID,
		SellerID:    sellerID,
		BuyOrderID:  buyOrderID,
		SellOrderID: sellOrderID,
		CreatedAt:   sql.NullTime{Time: time.Now(), Valid: true},
	})
	if err != nil {
		return fmt.Errorf("failed to record trade: %w", err)
	}

	// 2. Update Buyer and Seller Wallets
	tradeAmount := t.Price * t.Quantity
	requestID := fmt.Sprintf("trade-%s-%s", t.BuyOrderID, t.SellOrderID)

	// Deduct from buyer
	_, err = s.paySvc.ChargeWallet(ctx, t.BuyerID, -tradeAmount, requestID+"-buy")
	if err != nil {
		return fmt.Errorf("failed to deduct from buyer: %w", err)
	}

	// Add to seller
	_, err = s.paySvc.ChargeWallet(ctx, t.SellerID, tradeAmount, requestID+"-sell")
	if err != nil {
		return fmt.Errorf("failed to add to seller: %w", err)
	}

	// 3. Update both orders' statuses in DB
	// Buyer Order
	buyerStatus := "PARTIAL"
	if t.BuyerRemainingQty <= 0 {
		buyerStatus = "FILLED"
	}
	err = s.queries.UpdateExchangeOrderStatus(ctx, db.UpdateExchangeOrderStatusParams{
		ID:       buyOrderID,
		Status:   buyerStatus,
		Quantity: fmt.Sprintf("%.8f", t.BuyerRemainingQty),
	})
	if err != nil {
		return fmt.Errorf("failed to update buyer order status: %w", err)
	}

	// Seller Order
	sellerStatus := "PARTIAL"
	if t.SellerRemainingQty <= 0 {
		sellerStatus = "FILLED"
	}
	err = s.queries.UpdateExchangeOrderStatus(ctx, db.UpdateExchangeOrderStatusParams{
		ID:       sellOrderID,
		Status:   sellerStatus,
		Quantity: fmt.Sprintf("%.8f", t.SellerRemainingQty),
	})
	if err != nil {
		return fmt.Errorf("failed to update seller order status: %w", err)
	}

	return nil
}
