package billing

import (
	"context"
	"errors"
	"fmt"

	"grove/internal/db"
	"grove/internal/id"
)

// CapitalizeFixedAsset registers a tangible fixed asset and posts Dr. 1500 Fixed Assets / Cr. 1001 Cash (Scenario 13).
func (s *Service) CapitalizeFixedAsset(ctx context.Context, assetCode, name string, acquisitionCost, salvageValue int64, usefulLifeMonths int32, method db.DepreciationMethod, operator string) (*db.FixedAsset, *db.JournalEntry, error) {
	if assetCode == "" || name == "" || acquisitionCost <= 0 || usefulLifeMonths <= 0 {
		return nil, nil, errors.New("asset_code, name, positive acquisition_cost, and positive useful_life_months are required")
	}
	if salvageValue < 0 || salvageValue >= acquisitionCost {
		return nil, nil, errors.New("salvage_value must be non-negative and less than acquisition_cost")
	}
	if method != db.DeprStraightLine && method != db.DeprDecliningBal {
		return nil, nil, fmt.Errorf("unsupported depreciation method: %s", method)
	}
	if operator == "" {
		operator = "asset_mgr"
	}

	faRepo, ok := s.financeRepo.(db.FixedAssetRepository)
	if !ok {
		return nil, nil, errors.New("finance repository does not support FixedAssetRepository")
	}

	asset := &db.FixedAsset{
		ID:                 id.NewWithPrefix("fa_"),
		AssetCode:          assetCode,
		Name:               name,
		AcquisitionCost:    acquisitionCost,
		SalvageValue:       salvageValue,
		UsefulLifeMonths:   usefulLifeMonths,
		DepreciationMethod: method,
		BookValue:          acquisitionCost,
		Status:             "ACTIVE",
		CreatedBy:          operator,
		UpdatedBy:          operator,
	}
	if err := faRepo.CreateFixedAsset(ctx, asset); err != nil {
		return nil, nil, err
	}

	jeID := id.NewWithPrefix("je_")
	je := &db.JournalEntry{
		ID:          jeID,
		Description: fmt.Sprintf("Capitalize Fixed Asset %s (%s)", asset.AssetCode, asset.Name),
		TotalAmount: acquisitionCost,
		CreatedBy:   operator,
		UpdatedBy:   operator,
	}
	lines := []*db.JournalLine{
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1500", AccountName: "고정자산", DebitAmount: acquisitionCost, CreatedBy: operator, UpdatedBy: operator},
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1001", AccountName: "보통예금", CreditAmount: acquisitionCost, CreatedBy: operator, UpdatedBy: operator},
	}
	if err := s.postJournal(ctx, je, lines, operator); err != nil {
		return nil, nil, err
	}
	return asset, je, nil
}

// RunMonthlyDepreciation computes 1 month of depreciation (Straight-Line or Double-Declining)
// and posts Dr. 6010 Depreciation Expense / Cr. 1510 Accumulated Depreciation (Scenario 13).
func (s *Service) RunMonthlyDepreciation(ctx context.Context, assetID, operator string) (*db.FixedAsset, *db.JournalEntry, error) {
	if assetID == "" {
		return nil, nil, errors.New("asset_id is required")
	}
	if operator == "" {
		operator = "asset_mgr"
	}
	faRepo, ok := s.financeRepo.(db.FixedAssetRepository)
	if !ok {
		return nil, nil, errors.New("finance repository does not support FixedAssetRepository")
	}

	asset, err := faRepo.GetFixedAsset(ctx, assetID)
	if err != nil {
		return nil, nil, err
	}
	if asset.Status != "ACTIVE" {
		return nil, nil, errors.New("cannot depreciate disposed fixed asset")
	}

	remainingDepreciable := asset.BookValue - asset.SalvageValue
	if remainingDepreciable <= 0 {
		return nil, nil, errors.New("asset is already fully depreciated to salvage value")
	}

	var monthlyDepr int64
	if asset.DepreciationMethod == db.DeprStraightLine {
		monthlyDepr = (asset.AcquisitionCost - asset.SalvageValue) / int64(asset.UsefulLifeMonths)
	} else {
		monthlyDepr = (asset.BookValue * 2) / int64(asset.UsefulLifeMonths)
	}
	if monthlyDepr <= 0 {
		monthlyDepr = 1
	}
	if monthlyDepr > remainingDepreciable {
		monthlyDepr = remainingDepreciable
	}

	updated, err := faRepo.ApplyDepreciation(ctx, assetID, monthlyDepr, operator)
	if err != nil {
		return nil, nil, err
	}

	jeID := id.NewWithPrefix("je_")
	je := &db.JournalEntry{
		ID:          jeID,
		Description: fmt.Sprintf("Monthly Depreciation for %s (%s)", asset.AssetCode, asset.DepreciationMethod),
		TotalAmount: monthlyDepr,
		CreatedBy:   operator,
		UpdatedBy:   operator,
	}
	lines := []*db.JournalLine{
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "6010", AccountName: "감가상각비", DebitAmount: monthlyDepr, CreatedBy: operator, UpdatedBy: operator},
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1510", AccountName: "감가상각누계액", CreditAmount: monthlyDepr, CreatedBy: operator, UpdatedBy: operator},
	}
	if err := s.postJournal(ctx, je, lines, operator); err != nil {
		return nil, nil, err
	}
	return updated, je, nil
}

// DisposeFixedAsset derecognizes a fixed asset and records disposal gain (7001) or loss (6020) (Scenario 13).
func (s *Service) DisposeFixedAsset(ctx context.Context, assetID string, saleProceeds int64, operator string) (*db.FixedAsset, *db.JournalEntry, error) {
	if assetID == "" || saleProceeds < 0 {
		return nil, nil, errors.New("asset_id and non-negative sale_proceeds are required")
	}
	if operator == "" {
		operator = "asset_mgr"
	}
	faRepo, ok := s.financeRepo.(db.FixedAssetRepository)
	if !ok {
		return nil, nil, errors.New("finance repository does not support FixedAssetRepository")
	}

	disposed, err := faRepo.DisposeFixedAsset(ctx, assetID, operator)
	if err != nil {
		return nil, nil, err
	}

	jeID := id.NewWithPrefix("je_")
	var lines []*db.JournalLine
	if saleProceeds > 0 {
		lines = append(lines, &db.JournalLine{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1001", AccountName: "보통예금", DebitAmount: saleProceeds, CreatedBy: operator, UpdatedBy: operator})
	}
	if disposed.AccumulatedDepreciation > 0 {
		lines = append(lines, &db.JournalLine{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1510", AccountName: "감가상각누계액", DebitAmount: disposed.AccumulatedDepreciation, CreatedBy: operator, UpdatedBy: operator})
	}
	lines = append(lines, &db.JournalLine{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1500", AccountName: "고정자산", CreditAmount: disposed.AcquisitionCost, CreatedBy: operator, UpdatedBy: operator})

	gainOrLoss := saleProceeds - disposed.BookValue
	totalDr := saleProceeds + disposed.AccumulatedDepreciation
	if gainOrLoss > 0 {
		lines = append(lines, &db.JournalLine{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "7001", AccountName: "유형자산처분이익", CreditAmount: gainOrLoss, CreatedBy: operator, UpdatedBy: operator})
	} else if gainOrLoss < 0 {
		loss := -gainOrLoss
		totalDr += loss
		lines = append(lines, &db.JournalLine{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "6020", AccountName: "유형자산처분손실", DebitAmount: loss, CreatedBy: operator, UpdatedBy: operator})
	}

	je := &db.JournalEntry{
		ID:          jeID,
		Description: fmt.Sprintf("Dispose Fixed Asset %s (proceeds=%d)", disposed.AssetCode, saleProceeds),
		TotalAmount: totalDr,
		CreatedBy:   operator,
		UpdatedBy:   operator,
	}
	if err := s.postJournal(ctx, je, lines, operator); err != nil {
		return nil, nil, err
	}
	return disposed, je, nil
}
