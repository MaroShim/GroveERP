package docgen

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"grove/internal/db"
	"grove/internal/id"
)

// BulkImportError identifies a specific validation failure in an uploaded CSV row (Scenario 33).
type BulkImportError struct {
	RowNumber int    `json:"row_number"`
	Reason    string `json:"reason"`
}

// BulkImportReport summarizes Dry-Run validation and atomic commit results (Scenario 33).
type BulkImportReport struct {
	TotalRows    int               `json:"total_rows"`
	ImportedRows int               `json:"imported_rows"`
	Committed    bool              `json:"committed"`
	Errors       []BulkImportError `json:"errors,omitempty"`
}

// DryRunAndImportItemsCSV parses CSV rows (sku,name,price), performs full Dry-Run validation first,
// and commits ALL items only when 0 validation errors exist (preventing partial commits) (Scenario 33).
func DryRunAndImportItemsCSV(ctx context.Context, repo db.ItemRepository, csvData []byte, dryRunOnly bool, actor string) (*BulkImportReport, error) {
	if repo == nil && !dryRunOnly {
		return nil, errors.New("item repository is required for commit")
	}
	if actor == "" {
		actor = "bulk_importer"
	}
	// Strip optional UTF-8 BOM
	clean := bytes.TrimPrefix(csvData, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(clean))
	records, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("parse CSV: %w", err)
	}
	if len(records) <= 1 {
		return nil, errors.New("CSV must contain a header row and at least one data row")
	}

	report := &BulkImportReport{TotalRows: len(records) - 1}
	seenSKU := make(map[string]bool)
	var staged []*db.Item

	for i, row := range records[1:] {
		rowNum := i + 2
		if len(row) < 3 {
			report.Errors = append(report.Errors, BulkImportError{RowNumber: rowNum, Reason: "expected 3 columns: sku,name,price"})
			continue
		}
		sku := strings.TrimSpace(row[0])
		name := strings.TrimSpace(row[1])
		priceStr := strings.TrimSpace(row[2])
		if sku == "" || name == "" {
			report.Errors = append(report.Errors, BulkImportError{RowNumber: rowNum, Reason: "sku and name are required"})
			continue
		}
		if seenSKU[sku] {
			report.Errors = append(report.Errors, BulkImportError{RowNumber: rowNum, Reason: "duplicate sku in file: " + sku})
			continue
		}
		seenSKU[sku] = true

		price, err := strconv.ParseInt(priceStr, 10, 64)
		if err != nil || price <= 0 {
			report.Errors = append(report.Errors, BulkImportError{RowNumber: rowNum, Reason: "price must be a positive integer"})
			continue
		}
		staged = append(staged, &db.Item{
			ID:        id.NewWithPrefix("item_"),
			SKU:       sku,
			Name:      name,
			Price:     price,
			CreatedBy: actor,
			UpdatedBy: actor,
		})
	}

	if len(report.Errors) > 0 || dryRunOnly {
		return report, nil
	}

	for _, it := range staged {
		if err := repo.Create(ctx, it); err != nil {
			return report, fmt.Errorf("commit item %s: %w", it.SKU, err)
		}
		report.ImportedRows++
	}
	report.Committed = true
	return report, nil
}

// StreamExportOrdersCSV streams orders using O(1) ULID keyset pagination with UTF-8 BOM (Scenario 34).
func StreamExportOrdersCSV(ctx context.Context, cursorRepo db.OrderCursorRepository, w io.Writer, pageSize int32) (int, error) {
	if cursorRepo == nil || w == nil {
		return 0, errors.New("cursor repository and writer are required")
	}
	if pageSize <= 0 {
		pageSize = 100
	}

	// Write UTF-8 BOM for Excel Korean compatibility
	if _, err := w.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return 0, err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"order_id", "customer_id", "total_amount", "status", "created_at"}); err != nil {
		return 0, err
	}

	cursor := ""
	totalExported := 0
	for {
		batch, err := cursorRepo.ListByCursor(ctx, cursor, pageSize)
		if err != nil {
			return totalExported, err
		}
		if len(batch) == 0 {
			break
		}
		for _, o := range batch {
			if err := cw.Write([]string{
				o.ID,
				o.CustomerID,
				strconv.FormatInt(o.TotalAmount, 10),
				o.Status,
				o.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
			}); err != nil {
				return totalExported, err
			}
			totalExported++
			cursor = o.ID
		}
		cw.Flush()
		if err := cw.Error(); err != nil {
			return totalExported, err
		}
		if int32(len(batch)) < pageSize {
			break
		}
	}
	cw.Flush()
	return totalExported, cw.Error()
}
