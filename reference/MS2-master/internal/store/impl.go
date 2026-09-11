package store

import (
	"context"
	"database/sql"
	"fmt"
	db "ms2/infrastructure/postgres"
	"ms2/internal/payment"

	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	"github.com/redis/rueidis"
)

// LocalService implements Store.Service for monolithic deployment.
type LocalService struct {
	db      *sql.DB
	queries *db.Queries
	payment payment.Service
	cache   rueidis.Client
}

func NewLocalService(dbConn *sql.DB, paymentSvc payment.Service, cache rueidis.Client) *LocalService {
	return &LocalService{
		db:      dbConn,
		queries: db.New(dbConn),
		payment: paymentSvc,
		cache:   cache,
	}
}

func (s *LocalService) ListItems(ctx context.Context) ([]*Item, error) {
	cacheKey := "store:v1:items"

	// 1. Try Cache
	resp := s.cache.DoCache(ctx, s.cache.B().Get().Key(cacheKey).Cache(), 5*time.Minute)
	if err := resp.Error(); err == nil {
		var items []*Item
		val, _ := resp.ToString()
		if err := sonic.UnmarshalString(val, &items); err == nil {
			return items, nil
		}
	}

	// 2. Cache Miss: Query DB
	dbItems, err := s.queries.ListStoreItems(ctx)
	if err != nil {
		return nil, err
	}

	items := make([]*Item, len(dbItems))
	for i, dbi := range dbItems {
		var price float64
		fmt.Sscanf(dbi.Price, "%f", &price)
		items[i] = &Item{
			ID:          dbi.ID.String(),
			Name:        dbi.Name,
			Description: dbi.Description,
			Price:       price,
			Stock:       dbi.Stock,
		}
	}

	// 3. Update Cache (Async)
	go func() {
		val, _ := sonic.MarshalString(items)
		_ = s.cache.Do(context.Background(), s.cache.B().Set().Key(cacheKey).Value(val).Ex(5*time.Minute).Build())
	}()

	return items, nil
}

func (s *LocalService) AddItem(ctx context.Context, name, description string, price float64, stock int32) (string, error) {
	id := uuid.New()
	_, err := s.queries.CreateStoreItem(ctx, db.CreateStoreItemParams{
		ID:          id,
		Name:        name,
		Description: description,
		Price:       fmt.Sprintf("%.2f", price),
		Stock:       stock,
	})
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

func (s *LocalService) PurchaseItem(ctx context.Context, itemID string, quantity int32, userID string) (*PurchaseResult, error) {
	id, err := uuid.Parse(itemID)
	if err != nil {
		return nil, err
	}

	// 1. Get item details
	item, err := s.queries.GetStoreItem(ctx, id)
	if err != nil {
		if err == sql.ErrNoRows {
			return &PurchaseResult{Success: false, Message: "Item not found"}, nil
		}
		return nil, err
	}

	if item.Stock < quantity {
		return &PurchaseResult{Success: false, Message: "Insufficient stock"}, nil
	}

	var price float64
	fmt.Sscanf(item.Price, "%f", &price)
	totalPrice := price * float64(quantity)

	// 2. Call Payment Service to deduct balance
	requestID := uuid.New().String()
	txID, err := s.payment.PurchaseProduct(ctx, userID, itemID, totalPrice, requestID)
	if err != nil {
		return &PurchaseResult{Success: false, Message: fmt.Sprintf("Payment failed: %v", err)}, nil
	}

	// 3. Deduct stock
	err = s.queries.UpdateStoreItemStock(ctx, db.UpdateStoreItemStockParams{
		ID:    id,
		Stock: -quantity,
	})
	if err != nil {
		fmt.Printf("WARNING: Technical failure in stock deduction after payment: %v\n", err)
	}

	// 4. Record Order
	_, err = s.queries.CreateOrder(ctx, db.CreateOrderParams{
		ID:       uuid.New(),
		UserID:   uuid.MustParse(userID),
		ItemID:   id,
		Price:    fmt.Sprintf("%.2f", totalPrice),
		Quantity: quantity,
	})
	if err != nil {
		fmt.Printf("WARNING: Failed to record order history: %v\n", err)
	}

	return &PurchaseResult{
		TransactionID: txID,
		Success:       true,
		Message:       "Purchase successful",
	}, nil
}

func (s *LocalService) ListOrders(ctx context.Context, userID string) ([]*Order, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, err
	}

	dbOrders, err := s.queries.ListOrders(ctx, uid)
	if err != nil {
		return nil, err
	}

	orders := make([]*Order, len(dbOrders))
	for i, o := range dbOrders {
		var price float64
		fmt.Sscanf(o.Price, "%f", &price)
		orders[i] = &Order{
			ID:              o.ID.String(),
			Price:           price,
			Quantity:        o.Quantity,
			ItemName:        o.ItemName,
			ItemDescription: o.ItemDescription,
			CreatedAt:       o.CreatedAt.Time.String(),
		}
	}
	return orders, nil
}
