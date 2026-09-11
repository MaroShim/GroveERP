package idl

import (
	"testing"

	billingv1 "grove/kitex_gen/billing/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	orderv1 "grove/kitex_gen/order/v1"
	productv1 "grove/kitex_gen/product/v1"
)

func TestProtobufSSOTSerialization(t *testing.T) {
	t.Run("Product", func(t *testing.T) {
		prod := &productv1.Product{
			Id:    "prod_100",
			Sku:   "SKU-TEST-100",
			Name:  "Test Product",
			Price: 15000,
		}
		data, err := prod.Marshal(nil)
		if err != nil {
			t.Fatalf("failed to marshal Product: %v", err)
		}
		unmarshaled := &productv1.Product{}
		if err := unmarshaled.Unmarshal(data); err != nil {
			t.Fatalf("failed to unmarshal Product: %v", err)
		}
		if unmarshaled.Sku != prod.Sku || unmarshaled.Price != prod.Price {
			t.Errorf("expected %+v, got %+v", prod, unmarshaled)
		}
	})

	t.Run("Inventory", func(t *testing.T) {
		inv := &inventoryv1.Inventory{
			ItemId:            "prod_100",
			Quantity:          100,
			ReservedQuantity:  20,
			AvailableQuantity: 80,
		}
		data, err := inv.Marshal(nil)
		if err != nil {
			t.Fatalf("failed to marshal Inventory: %v", err)
		}
		unmarshaled := &inventoryv1.Inventory{}
		if err := unmarshaled.Unmarshal(data); err != nil {
			t.Fatalf("failed to unmarshal Inventory: %v", err)
		}
		if unmarshaled.AvailableQuantity != 80 {
			t.Errorf("expected available 80, got %d", unmarshaled.AvailableQuantity)
		}
	})

	t.Run("Order", func(t *testing.T) {
		ord := &orderv1.Order{
			Id:             "order_100",
			CustomerId:     "cust_1",
			TotalAmount:    30000,
			Status:         "PENDING",
			IdempotencyKey: "ik_test_100",
			Items: []*orderv1.OrderItem{
				{
					Id:        "oi_1",
					OrderId:   "order_100",
					ItemId:    "prod_100",
					Quantity:  2,
					UnitPrice: 15000,
				},
			},
		}
		data, err := ord.Marshal(nil)
		if err != nil {
			t.Fatalf("failed to marshal Order: %v", err)
		}
		unmarshaled := &orderv1.Order{}
		if err := unmarshaled.Unmarshal(data); err != nil {
			t.Fatalf("failed to unmarshal Order: %v", err)
		}
		if len(unmarshaled.Items) != 1 || unmarshaled.Items[0].Quantity != 2 {
			t.Errorf("expected 1 item with qty 2, got %+v", unmarshaled.Items)
		}
	})

	t.Run("Billing", func(t *testing.T) {
		inv := &billingv1.Invoice{
			Id:         "inv_100",
			OrderId:    "order_100",
			CustomerId: "cust_1",
			Amount:     30000,
			Status:     "ISSUED",
		}
		data, err := inv.Marshal(nil)
		if err != nil {
			t.Fatalf("failed to marshal Invoice: %v", err)
		}
		unmarshaled := &billingv1.Invoice{}
		if err := unmarshaled.Unmarshal(data); err != nil {
			t.Fatalf("failed to unmarshal Invoice: %v", err)
		}
		if unmarshaled.Amount != 30000 {
			t.Errorf("expected amount 30000, got %d", unmarshaled.Amount)
		}
	})
}
