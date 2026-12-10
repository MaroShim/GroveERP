package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"

	"grove/internal/hermetic"
	orderv1 "grove/kitex_gen/order/v1"
)

// Scenario 35 (Grid UX): htmx Multi-Item Recalculation & Validation with Input Preservation
func TestPhase10_Scenario35_HTMXMultiItemGridUX(t *testing.T) {
	ctx := context.Background()
	harness, err := hermetic.NewHarness()
	if err != nil {
		t.Fatalf("NewHarness failed: %v", err)
	}
	dashH, err := NewDashboardHandler(harness.Bridge)
	if err != nil {
		t.Fatalf("NewDashboardHandler failed: %v", err)
	}

	h := server.Default(server.WithHostPorts(":0"))
	h.POST("/dashboard/grid/recalculate", dashH.GridRecalculate)

	// 1. Valid 2-row grid: 2*100,000 + 3*50,000 = 350,000 supply + 35,000 VAT = 385,000 total
	form := url.Values{}
	form.Add("item_id[]", "item_a")
	form.Add("qty[]", "2")
	form.Add("unit_price[]", "100000")
	form.Add("item_id[]", "item_b")
	form.Add("qty[]", "3")
	form.Add("unit_price[]", "50000")
	encoded := form.Encode()

	w := ut.PerformRequest(h.Engine, http.MethodPost, "/dashboard/grid/recalculate",
		&ut.Body{Body: bytes.NewBufferString(encoded), Len: len(encoded)},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
		ut.Header{Key: "HX-Request", Value: "true"},
	)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `data-supply="350000"`) || !strings.Contains(body, `data-tax="35000"`) || !strings.Contains(body, `data-total="385000"`) {
		t.Fatalf("unexpected grid calculation HTML: %s", body)
	}

	// 2. Invalid row (qty=-5) preserves entered item_id and displays inline error
	badForm := url.Values{}
	badForm.Add("item_id[]", "item_preserved")
	badForm.Add("qty[]", "-5")
	badForm.Add("unit_price[]", "10000")
	badEnc := badForm.Encode()
	wBad := ut.PerformRequest(h.Engine, http.MethodPost, "/dashboard/grid/recalculate",
		&ut.Body{Body: bytes.NewBufferString(badEnc), Len: len(badEnc)},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
	)
	if wBad.Code != http.StatusOK || !strings.Contains(wBad.Body.String(), "item_preserved") || !strings.Contains(wBad.Body.String(), "grid-error") {
		t.Fatalf("expected preserved input & error message, got: %s", wBad.Body.String())
	}
	_ = ctx
}

// Scenario 36 (Search & KPI): Unified Search, Filter & Executive KPI Dashboard
func TestPhase10_Scenario36_SearchAndExecutiveKPI(t *testing.T) {
	ctx := context.Background()
	harness, err := hermetic.NewHarness()
	if err != nil {
		t.Fatalf("NewHarness failed: %v", err)
	}
	_ = harness.SeedDemoData(ctx)
	_, _ = harness.Order.CreateOrder(ctx, &orderv1.CreateOrderRequest{
		CustomerId: "cust_hermetic_corp", IdempotencyKey: "ik_kpi_1",
		Items: []*orderv1.CreateOrderItemInput{{ItemId: "item_hermetic_aeron", Quantity: 2, UnitPrice: 1250000}},
	})
	_, _ = harness.Registry.Customers().AdjustBalance(ctx, "cust_hermetic_corp", 2500000, "tester")

	dashH, err := NewDashboardHandler(harness.Bridge)
	if err != nil {
		t.Fatalf("NewDashboardHandler failed: %v", err)
	}

	h := server.Default(server.WithHostPorts(":0"))
	h.GET("/dashboard/search-kpi", dashH.SearchAndKPI)

	w := ut.PerformRequest(h.Engine, http.MethodGet, "/dashboard/search-kpi?q=cust_hermetic_corp&status=PENDING", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `data-count="1"`) || !strings.Contains(body, `data-revenue="2500000"`) || !strings.Contains(body, `data-ar="2500000"`) {
		t.Fatalf("unexpected KPI dashboard HTML: %s", body)
	}
}
