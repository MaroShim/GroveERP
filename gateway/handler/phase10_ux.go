package handler

import (
	"bytes"
	"context"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	customerv1 "grove/kitex_gen/customer/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
)

// GridLineInput represents a single row in the htmx multi-item entry grid (Scenario 35).
type GridLineInput struct {
	Index     int
	ItemID    string
	Quantity  int32
	UnitPrice int64
	LineTotal int64
	ErrorMsg  string
}

// GridRecalcViewData holds real-time grid calculation totals and preserved input rows (Scenario 35).
type GridRecalcViewData struct {
	Rows         []GridLineInput
	SupplyAmount int64
	TaxAmount    int64
	TotalAmount  int64
	HasErrors    bool
}

var gridPartialTmpl = template.Must(template.New("grid_partial").Parse(`
<div id="grid-summary" hx-swap-oob="true">
  <span data-supply="{{.SupplyAmount}}">Supply: {{.SupplyAmount}}</span>
  <span data-tax="{{.TaxAmount}}">VAT(10%): {{.TaxAmount}}</span>
  <span data-total="{{.TotalAmount}}">Total: {{.TotalAmount}}</span>
  {{if .HasErrors}}<div class="grid-error">Validation failed; inputs preserved.</div>{{end}}
</div>
<tbody id="grid-rows">
{{range .Rows}}
  <tr data-row="{{.Index}}">
    <td><input name="item_id[]" value="{{.ItemID}}" /></td>
    <td><input name="qty[]" value="{{.Quantity}}" /></td>
    <td><input name="unit_price[]" value="{{.UnitPrice}}" /></td>
    <td class="line-total">{{.LineTotal}}</td>
    <td>{{if .ErrorMsg}}<span class="err">{{.ErrorMsg}}</span>{{end}}</td>
  </tr>
{{end}}
</tbody>`))

// GridRecalculate handles htmx multi-item grid recalculation & validation while preserving user inputs (Scenario 35).
func (h *DashboardHandler) GridRecalculate(ctx context.Context, c *app.RequestContext) {
	var itemIDs, qtys, prices []string
	c.PostArgs().VisitAll(func(key, val []byte) {
		switch string(key) {
		case "item_id[]":
			itemIDs = append(itemIDs, string(val))
		case "qty[]":
			qtys = append(qtys, string(val))
		case "unit_price[]":
			prices = append(prices, string(val))
		}
	})

	n := len(itemIDs)
	if len(qtys) > n {
		n = len(qtys)
	}
	if len(prices) > n {
		n = len(prices)
	}

	data := GridRecalcViewData{Rows: make([]GridLineInput, 0, n)}
	for i := 0; i < n; i++ {
		var itemID, qtyStr, priceStr string
		if i < len(itemIDs) {
			itemID = strings.TrimSpace(itemIDs[i])
		}
		if i < len(qtys) {
			qtyStr = strings.TrimSpace(qtys[i])
		}
		if i < len(prices) {
			priceStr = strings.TrimSpace(prices[i])
		}

		q64, qErr := strconv.ParseInt(qtyStr, 10, 32)
		p64, pErr := strconv.ParseInt(priceStr, 10, 64)
		row := GridLineInput{
			Index:     i + 1,
			ItemID:    itemID,
			Quantity:  int32(q64),
			UnitPrice: p64,
		}
		if itemID == "" || qErr != nil || q64 <= 0 || pErr != nil || p64 < 0 {
			row.ErrorMsg = "invalid item, qty, or unit_price"
			data.HasErrors = true
		} else {
			row.LineTotal = q64 * p64
			data.SupplyAmount += row.LineTotal
		}
		data.Rows = append(data.Rows, row)
	}

	data.TaxAmount = data.SupplyAmount / 10
	data.TotalAmount = data.SupplyAmount + data.TaxAmount

	var out bytes.Buffer
	if err := gridPartialTmpl.Execute(&out, data); err != nil {
		c.String(consts.StatusInternalServerError, err.Error())
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", out.Bytes())
}

// SearchKPIViewData holds filtered search matches and Executive KPI metrics (Scenario 36).
type SearchKPIViewData struct {
	Query                 string
	StatusFilter          string
	MatchedOrderCount     int
	TotalRevenue          int64
	LowStockAlertCount    int
	OutstandingReceivable int64
}

var searchKPITmpl = template.Must(template.New("search_kpi").Parse(`
<div id="kpi-dashboard">
  <div class="kpi-query">q={{.Query}} status={{.StatusFilter}}</div>
  <div class="kpi-orders" data-count="{{.MatchedOrderCount}}">Orders: {{.MatchedOrderCount}}</div>
  <div class="kpi-revenue" data-revenue="{{.TotalRevenue}}">Revenue: {{.TotalRevenue}}</div>
  <div class="kpi-lowstock" data-lowstock="{{.LowStockAlertCount}}">LowStock: {{.LowStockAlertCount}}</div>
  <div class="kpi-ar" data-ar="{{.OutstandingReceivable}}">AR: {{.OutstandingReceivable}}</div>
</div>`))

// SearchAndKPI handles unified search, status filtering, and real-time Executive KPI aggregation (Scenario 36).
func (h *DashboardHandler) SearchAndKPI(ctx context.Context, c *app.RequestContext) {
	q := strings.ToLower(strings.TrimSpace(string(c.QueryArgs().Peek("q"))))
	statusFilter := strings.ToUpper(strings.TrimSpace(string(c.QueryArgs().Peek("status"))))

	orders := h.fetchOrders(ctx)
	var matched int
	var revenue int64
	for _, o := range orders {
		if statusFilter != "" && strings.ToUpper(o.Status) != statusFilter {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(o.Id), q) && !strings.Contains(strings.ToLower(o.CustomerId), q) {
			continue
		}
		matched++
		revenue += o.TotalAmount
	}

	var lowStock int
	if invRes, err := h.bridge.Inventory().ListInventory(ctx, &inventoryv1.ListInventoryRequest{Limit: 100}); err == nil && invRes != nil {
		for _, inv := range invRes.Items {
			if inv.AvailableQuantity <= inv.SafetyStockThreshold {
				lowStock++
			}
		}
	}

	var totalAR int64
	if custRes, err := h.bridge.Customer().ListCustomers(ctx, &customerv1.ListCustomersRequest{Limit: 100}); err == nil && custRes != nil {
		for _, cu := range custRes.Items {
			totalAR += cu.OutstandingBalance
		}
	}

	data := SearchKPIViewData{
		Query:                 q,
		StatusFilter:          statusFilter,
		MatchedOrderCount:     matched,
		TotalRevenue:          revenue,
		LowStockAlertCount:    lowStock,
		OutstandingReceivable: totalAR,
	}
	var out bytes.Buffer
	if err := searchKPITmpl.Execute(&out, data); err != nil {
		c.String(consts.StatusInternalServerError, err.Error())
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", out.Bytes())
}
