package exchange

import (
	"testing"
	"time"
)

func TestOrderBook_Matching(t *testing.T) {
	ob := NewOrderBook()
	symbol := "GOLD"

	// 1. Add a SELL order (Limit Sell)
	sellOrder := &Order{
		ID:                "s1",
		UserID:            "seller1",
		Symbol:            symbol,
		Quantity:          10,
		RemainingQuantity: 10,
		Price:             100,
		Side:              "SELL",
		CreatedAt:         time.Now(),
	}
	trades := ob.AddOrder(sellOrder)
	if len(trades) != 0 {
		t.Errorf("Expected 0 trades, got %d", len(trades))
	}

	// 2. Add a BUY order at lower price (No match)
	buyOrder1 := &Order{
		ID:                "b1",
		UserID:            "buyer1",
		Symbol:            symbol,
		Quantity:          5,
		RemainingQuantity: 5,
		Price:             90,
		Side:              "BUY",
		CreatedAt:         time.Now(),
	}
	trades = ob.AddOrder(buyOrder1)
	if len(trades) != 0 {
		t.Errorf("Expected 0 trades, got %d", len(trades))
	}

	// 3. Add a BUY order at matching price
	buyOrder2 := &Order{
		ID:                "b2",
		UserID:            "buyer2",
		Symbol:            symbol,
		Quantity:          15,
		RemainingQuantity: 15,
		Price:             100,
		Side:              "BUY",
		CreatedAt:         time.Now(),
	}
	trades = ob.AddOrder(buyOrder2)

	if len(trades) != 1 {
		t.Fatalf("Expected 1 trade, got %d", len(trades))
	}

	trade := trades[0]
	if trade.Quantity != 10 {
		t.Errorf("Expected trade qty 10, got %.2f", trade.Quantity)
	}
	if trade.Price != 100 {
		t.Errorf("Expected trade price 100, got %.2f", trade.Price)
	}
	if buyOrder2.RemainingQuantity != 5 {
		t.Errorf("Expected buyer remaining qty 5, got %.2f", buyOrder2.RemainingQuantity)
	}
}

func TestOrderBook_PriceTimePriority(t *testing.T) {
	ob := NewOrderBook()
	symbol := "BTC"

	// Add two SELL orders at same price, different times
	s1 := &Order{ID: "s1", UserID: "u1", Symbol: symbol, Quantity: 10, Price: 50000, Side: "SELL", CreatedAt: time.Now().Add(-1 * time.Minute)}
	s2 := &Order{ID: "s2", UserID: "u2", Symbol: symbol, Quantity: 10, Price: 50000, Side: "SELL", CreatedAt: time.Now()}

	ob.AddOrder(s1)
	ob.AddOrder(s2)

	// Add BUY order that matches partially with first seller
	b1 := &Order{ID: "b1", UserID: "u3", Symbol: symbol, Quantity: 5, Price: 60000, Side: "BUY", CreatedAt: time.Now()}
	trades := ob.AddOrder(b1)

	if len(trades) != 1 {
		t.Fatalf("Expected 1 trade, got %d", len(trades))
	}
	if trades[0].SellOrderID != "s1" {
		t.Errorf("Expected s1 to be matched first (time priority), got %s", trades[0].SellOrderID)
	}
}
