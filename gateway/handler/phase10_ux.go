package handler

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"grove/internal/docgen"
	customerv1 "grove/kitex_gen/customer/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	orderv1 "grove/kitex_gen/order/v1"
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
	if h.bridge != nil && h.bridge.Inventory() != nil {
		if invRes, err := h.bridge.Inventory().ListInventory(ctx, &inventoryv1.ListInventoryRequest{Limit: 100}); err == nil && invRes != nil {
			for _, inv := range invRes.Items {
				if inv.AvailableQuantity <= inv.SafetyStockThreshold {
					lowStock++
				}
			}
		}
	}

	var totalAR int64
	if h.bridge != nil && h.bridge.Customer() != nil {
		if custRes, err := h.bridge.Customer().ListCustomers(ctx, &customerv1.ListCustomersRequest{Limit: 100}); err == nil && custRes != nil {
			for _, cu := range custRes.Items {
				totalAR += cu.OutstandingBalance
			}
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

// DownloadOrderPDF handles GET /dashboard/orders/:id/pdf using docgen.RenderTradeDocumentPDF (Scenario 31).
func (h *DashboardHandler) DownloadOrderPDF(ctx context.Context, c *app.RequestContext) {
	orderID := strings.TrimSpace(c.Param("id"))
	if orderID == "" || h.bridge == nil || h.bridge.Order() == nil {
		c.String(consts.StatusBadRequest, "invalid order id or order service unavailable")
		return
	}
	res, err := h.bridge.Order().GetOrder(ctx, &orderv1.GetOrderRequest{Id: orderID})
	if err != nil || res == nil || res.Order == nil {
		c.String(consts.StatusNotFound, "order not found")
		return
	}
	ord := res.Order
	lines := make([]docgen.TradeDocLine, 0, len(ord.Items))
	var supply int64
	for _, it := range ord.Items {
		amt := int64(it.Quantity) * it.UnitPrice
		supply += amt
		lines = append(lines, docgen.TradeDocLine{
			ItemName:  it.ItemId,
			Quantity:  it.Quantity,
			UnitPrice: it.UnitPrice,
			Amount:    amt,
		})
	}
	if len(lines) == 0 {
		lines = append(lines, docgen.TradeDocLine{
			ItemName:  "Order Summary",
			Quantity:  1,
			UnitPrice: ord.TotalAmount,
			Amount:    ord.TotalAmount,
		})
		supply = ord.TotalAmount
	}
	tax := supply / 10
	pdfBytes, err := docgen.RenderTradeDocumentPDF(docgen.TradeDocument{
		DocType:      "ORDER",
		DocNumber:    ord.Id,
		IssueDate:    ord.CreatedAt,
		SupplierName: "GroveERP",
		SupplierBNO:  "000-00-00000",
		BuyerName:    ord.CustomerId,
		BuyerBNO:     "-",
		StampLabel:   "OFFICIAL",
		Lines:        lines,
		SupplyAmount: supply,
		TaxAmount:    tax,
		TotalAmount:  supply + tax,
	})
	if err != nil {
		c.String(consts.StatusInternalServerError, fmt.Sprintf("failed to render PDF: %v", err))
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"order-%s.pdf\"", ord.Id))
	c.Data(consts.StatusOK, "application/pdf", pdfBytes)
}

// ExportOrdersCSV handles GET /dashboard/orders/export.csv to download orders as CSV (Scenario 34).
func (h *DashboardHandler) ExportOrdersCSV(ctx context.Context, c *app.RequestContext) {
	orders := h.fetchOrders(ctx)
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"id", "customer_id", "status", "total_amount", "created_at"})
	for _, o := range orders {
		_ = w.Write([]string{
			o.Id,
			o.CustomerId,
			o.Status,
			strconv.FormatInt(o.TotalAmount, 10),
			o.CreatedAt,
		})
	}
	w.Flush()
	c.Header("Content-Disposition", "attachment; filename=\"grove-orders.csv\"")
	c.Data(consts.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}
