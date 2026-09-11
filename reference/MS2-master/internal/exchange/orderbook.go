package exchange

import (
	"sort"
	"sync"
	"time"
)

// Trade represents a successful match between a buyer and a seller.
type Trade struct {
	Symbol             string
	Price              float64
	Quantity           float64
	BuyerID            string
	SellerID           string
	BuyOrderID         string
	SellOrderID        string
	BuyerRemainingQty  float64
	SellerRemainingQty float64
	Timestamp          time.Time
}

// OrderBook managed buy and sell orders for symbols.
type OrderBook struct {
	mu   sync.RWMutex
	bids map[string][]*Order // Buy orders
	asks map[string][]*Order // Sell orders
}

func NewOrderBook() *OrderBook {
	return &OrderBook{
		bids: make(map[string][]*Order),
		asks: make(map[string][]*Order),
	}
}

// AddOrder adds an order and performs matching.
func (ob *OrderBook) AddOrder(order *Order) []*Trade {
	ob.mu.Lock()
	defer ob.mu.Unlock()

	if order.RemainingQuantity <= 0 {
		order.RemainingQuantity = order.Quantity
	}
	if order.CreatedAt.IsZero() {
		order.CreatedAt = time.Now()
	}

	symbol := order.Symbol
	var trades []*Trade

	if order.Side == "BUY" {
		trades = ob.matchBuyOrder(order)
		if order.RemainingQuantity > 0 {
			ob.bids[symbol] = append(ob.bids[symbol], order)
			ob.sortBids(symbol)
		}
	} else {
		trades = ob.matchSellOrder(order)
		if order.RemainingQuantity > 0 {
			ob.asks[symbol] = append(ob.asks[symbol], order)
			ob.sortAsks(symbol)
		}
	}

	return trades
}

func (ob *OrderBook) matchBuyOrder(buyOrder *Order) []*Trade {
	symbol := buyOrder.Symbol
	asks := ob.asks[symbol]
	var trades []*Trade
	var remainingAsks []*Order

	for i, sellOrder := range asks {
		if buyOrder.RemainingQuantity <= 0 {
			remainingAsks = append(remainingAsks, asks[i:]...)
			break
		}

		if buyOrder.Price >= sellOrder.Price {
			matchQty := buyOrder.RemainingQuantity
			if sellOrder.RemainingQuantity < matchQty {
				matchQty = sellOrder.RemainingQuantity
			}

			trades = append(trades, &Trade{
				Symbol:             symbol,
				Price:              sellOrder.Price,
				Quantity:           matchQty,
				BuyerID:            buyOrder.UserID,
				SellerID:           sellOrder.UserID,
				BuyOrderID:         buyOrder.ID,
				SellOrderID:        sellOrder.ID,
				BuyerRemainingQty:  buyOrder.RemainingQuantity - matchQty,
				SellerRemainingQty: sellOrder.RemainingQuantity - matchQty,
				Timestamp:          time.Now(),
			})

			buyOrder.RemainingQuantity -= matchQty
			sellOrder.RemainingQuantity -= matchQty

			if sellOrder.RemainingQuantity > 0 {
				remainingAsks = append(remainingAsks, sellOrder)
				remainingAsks = append(remainingAsks, asks[i+1:]...)
				break
			}
		} else {
			remainingAsks = append(remainingAsks, asks[i:]...)
			break
		}
	}

	ob.asks[symbol] = remainingAsks
	return trades
}

func (ob *OrderBook) matchSellOrder(sellOrder *Order) []*Trade {
	symbol := sellOrder.Symbol
	bids := ob.bids[symbol]
	var trades []*Trade
	var remainingBids []*Order

	for i, buyOrder := range bids {
		if sellOrder.RemainingQuantity <= 0 {
			remainingBids = append(remainingBids, bids[i:]...)
			break
		}

		if sellOrder.Price <= buyOrder.Price {
			matchQty := sellOrder.RemainingQuantity
			if buyOrder.RemainingQuantity < matchQty {
				matchQty = buyOrder.RemainingQuantity
			}

			trades = append(trades, &Trade{
				Symbol:             symbol,
				Price:              buyOrder.Price,
				Quantity:           matchQty,
				BuyerID:            buyOrder.UserID,
				SellerID:           sellOrder.UserID,
				BuyOrderID:         buyOrder.ID,
				SellOrderID:        sellOrder.ID,
				BuyerRemainingQty:  buyOrder.RemainingQuantity - matchQty,
				SellerRemainingQty: sellOrder.RemainingQuantity - matchQty,
				Timestamp:          time.Now(),
			})

			sellOrder.RemainingQuantity -= matchQty
			buyOrder.RemainingQuantity -= matchQty

			if buyOrder.RemainingQuantity > 0 {
				remainingBids = append(remainingBids, buyOrder)
				remainingBids = append(remainingBids, bids[i+1:]...)
				break
			}
		} else {
			remainingBids = append(remainingBids, bids[i:]...)
			break
		}
	}

	ob.bids[symbol] = remainingBids
	return trades
}

func (ob *OrderBook) sortBids(symbol string) {
	sort.Slice(ob.bids[symbol], func(i, j int) bool {
		if ob.bids[symbol][i].Price == ob.bids[symbol][j].Price {
			return ob.bids[symbol][i].CreatedAt.Before(ob.bids[symbol][j].CreatedAt)
		}
		return ob.bids[symbol][i].Price > ob.bids[symbol][j].Price
	})
}

func (ob *OrderBook) sortAsks(symbol string) {
	sort.Slice(ob.asks[symbol], func(i, j int) bool {
		if ob.asks[symbol][i].Price == ob.asks[symbol][j].Price {
			return ob.asks[symbol][i].CreatedAt.Before(ob.asks[symbol][j].CreatedAt)
		}
		return ob.asks[symbol][i].Price < ob.asks[symbol][j].Price
	})
}
