package docgen

import (
	"context"
	"testing"
)

func FuzzDryRunAndImportItemsCSV(f *testing.F) {
	f.Add([]byte("sku,name,price\nSKU-1,Item One,15000\n"))
	f.Add([]byte("sku,name,price\n,Missing SKU,-100\n"))
	f.Add([]byte("\xEF\xBB\xBFsku,name,price\nA,B,0\n"))

	f.Fuzz(func(t *testing.T, data []byte) {
		report, err := DryRunAndImportItemsCSV(context.Background(), nil, data, true, "fuzz")
		if err == nil && report != nil && report.Committed {
			t.Fatal("dryRunOnly=true must never commit")
		}
	})
}
