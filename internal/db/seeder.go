package db

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// SeedItem defines a catalog item to be seeded.
type SeedItem struct {
	ID    string
	SKU   string
	Name  string
	Price int64
	Stock int32
}

// DefaultDemoItems provides realistic enterprise hardware catalog items.
var DefaultDemoItems = []SeedItem{
	{
		ID:    "prod_mbp16",
		SKU:   "MBP-16-M3MAX",
		Name:  "MacBook Pro 16 (M3 Max / 64GB / 1TB)",
		Price: 4800000,
		Stock: 50,
	},
	{
		ID:    "prod_dell4k",
		SKU:   "DELL-U2723QE",
		Name:  "Dell UltraSharp 27 4K USB-C Hub Monitor",
		Price: 890000,
		Stock: 80,
	},
	{
		ID:    "prod_keychron",
		SKU:   "KEYCHRON-Q1-PRO",
		Name:  "Keychron Q1 Pro Wireless Mechanical Keyboard",
		Price: 269000,
		Stock: 120,
	},
	{
		ID:    "prod_mxmaster",
		SKU:   "LOGI-MX-MASTER-3S",
		Name:  "Logitech MX Master 3S Wireless Mouse",
		Price: 139000,
		Stock: 150,
	},
	{
		ID:    "prod_aeron",
		SKU:   "HERMAN-AERON-B",
		Name:  "Herman Miller Aeron Chair Fully Loaded",
		Price: 2190000,
		Stock: 30,
	},
}

// SeedResult summarizes the records created or skipped during seeding.
type SeedResult struct {
	ItemsCreated       int
	ItemsSkipped       int
	InventoriesCreated int
	InventoriesSkipped int
	InvoicesCreated    int
	InvoicesSkipped    int
}

// SeedDemoData inserts foundational catalog items, initial inventory levels, and a sample ledger entry.
// It is completely idempotent; executing it multiple times will not duplicate records.
func SeedDemoData(ctx context.Context, repo RepositoryRegistry) (*SeedResult, error) {
	if repo == nil {
		return nil, errors.New("repository registry cannot be nil")
	}

	result := &SeedResult{}
	now := time.Now()

	// 1. Seed Product Items and Initial Inventory
	for _, it := range DefaultDemoItems {
		// Check if product exists by SKU
		existing, err := repo.Items().GetBySKU(ctx, it.SKU)
		if err == nil && existing != nil {
			result.ItemsSkipped++
		} else {
			item := &Item{
				ID:        it.ID,
				SKU:       it.SKU,
				Name:      it.Name,
				Price:     it.Price,
				CreatedAt: now,
				CreatedBy: "seeder",
				UpdatedAt: now,
				UpdatedBy: "seeder",
			}
			if err := repo.Items().Create(ctx, item); err != nil {
				if errors.Is(err, ErrDuplicateKey) {
					result.ItemsSkipped++
				} else {
					return nil, fmt.Errorf("failed to seed item %s: %w", it.SKU, err)
				}
			} else {
				result.ItemsCreated++
			}
		}

		// Check and seed inventory
		invExisting, err := repo.Inventories().Get(ctx, it.ID)
		if err == nil && invExisting != nil {
			result.InventoriesSkipped++
		} else {
			inv := &Inventory{
				ItemID:            it.ID,
				Quantity:          it.Stock,
				ReservedQuantity:  0,
				AvailableQuantity: it.Stock,
				CreatedAt:         now,
				CreatedBy:         "seeder",
				UpdatedAt:         now,
				UpdatedBy:         "seeder",
			}
			if err := repo.Inventories().Create(ctx, inv); err != nil {
				if errors.Is(err, ErrDuplicateKey) {
					result.InventoriesSkipped++
				} else {
					return nil, fmt.Errorf("failed to seed inventory for %s: %w", it.ID, err)
				}
			} else {
				result.InventoriesCreated++
			}
		}
	}

	// 2. Seed a sample Baseline Order & Double-Entry Ledger Entry
	demoInvID := "inv_demo_genesis"
	existingInv, err := repo.Billing().GetInvoice(ctx, demoInvID)
	if err == nil && existingInv != nil {
		result.InvoicesSkipped++
	} else {
		sampleAmount := int64(5690000)
		demoInvoice := &Invoice{
			ID:             demoInvID,
			OrderID:        "ord_demo_genesis",
			IdempotencyKey: "ik_demo_genesis",
			Amount:         sampleAmount,
			Status:         "POSTED",
			CreatedAt:      now,
			CreatedBy:      "seeder",
			UpdatedAt:      now,
			UpdatedBy:      "seeder",
		}
		if err := repo.Billing().CreateInvoice(ctx, demoInvoice); err != nil {
			if errors.Is(err, ErrDuplicateKey) {
				result.InvoicesSkipped++
			} else {
				return nil, fmt.Errorf("failed to seed demo invoice: %w", err)
			}
		} else {
			result.InvoicesCreated++

			// Create matching balanced double-entry journal (Rule 10 & 13)
			je := &JournalEntry{
				ID:          "je_demo_genesis",
				InvoiceID:   demoInvID,
				Description: "Initial Sales Order #ord_demo_genesis (cust_acme_corp)",
				TotalAmount: sampleAmount,
				CreatedAt:   now,
				CreatedBy:   "seeder",
				UpdatedAt:   now,
				UpdatedBy:   "seeder",
			}
			lines := []*JournalLine{
				{
					ID:             "jl_demo_genesis_dr",
					JournalEntryID: je.ID,
					AccountCode:    "1100",
					AccountName:    "Accounts Receivable (매출채권)",
					DebitAmount:    sampleAmount,
					CreditAmount:   0,
					CreatedAt:      now,
					CreatedBy:      "seeder",
					UpdatedAt:      now,
					UpdatedBy:      "seeder",
				},
				{
					ID:             "jl_demo_genesis_cr",
					JournalEntryID: je.ID,
					AccountCode:    "4100",
					AccountName:    "Sales Revenue (상품매출)",
					DebitAmount:    0,
					CreditAmount:   sampleAmount,
					CreatedAt:      now,
					CreatedBy:      "seeder",
					UpdatedAt:      now,
					UpdatedBy:      "seeder",
				},
			}
			if err := repo.Billing().CreateJournal(ctx, je, lines); err != nil {
				// Don't fail seeding if journal creation fails due to duplicate
				if !errors.Is(err, ErrDuplicateKey) {
					return nil, fmt.Errorf("failed to seed demo journal: %w", err)
				}
			}
		}
	}

	return result, nil
}
