package inventory

import (
	"context"
	"errors"
	"fmt"

	"grove/internal/db"
	"grove/internal/id"
)

// ScheduleWorkCenterOperation schedules minutes on a work center, blocking if daily_capacity_mins is exceeded (Scenario 22).
func (s *Service) ScheduleWorkCenterOperation(ctx context.Context, ops db.EnterpriseOpsRepository, code, scheduleDate string, mins int32, operator string) (*db.WorkCenter, error) {
	if ops == nil || code == "" || scheduleDate == "" || mins <= 0 {
		return nil, errors.New("ops repository, code, schedule_date, and positive mins are required")
	}
	if operator == "" {
		operator = "crp_scheduler"
	}
	return ops.ScheduleWorkCenter(ctx, code, scheduleDate, mins, operator)
}

// CreateQuarantineInspection places received or outbound goods in QUARANTINE without adding to sellable stock (Scenario 24).
func (s *Service) CreateQuarantineInspection(ctx context.Context, ops db.EnterpriseOpsRepository, inspType, itemID, warehouseID string, qty int32, operator string) (*db.QualityInspection, error) {
	if ops == nil || inspType == "" || itemID == "" || qty <= 0 {
		return nil, errors.New("ops repository, inspection_type, item_id, and positive qty are required")
	}
	if warehouseID == "" {
		warehouseID = "wh_default"
	}
	if operator == "" {
		operator = "qms_inspector"
	}
	qi := &db.QualityInspection{
		ID:             id.NewWithPrefix("qi_"),
		InspectionType: inspType,
		ItemID:         itemID,
		WarehouseID:    warehouseID,
		Quantity:       qty,
		Status:         "QUARANTINE",
		CreatedBy:      operator,
		UpdatedBy:      operator,
	}
	if err := ops.CreateQualityInspection(ctx, qi); err != nil {
		return nil, err
	}
	return qi, nil
}

// CompleteQualityInspection transitions QUARANTINE -> PASSED (restocks AVAILABLE) or FAILED (SCRAP loss journal) (Scenario 24).
func (s *Service) CompleteQualityInspection(ctx context.Context, ops db.EnterpriseOpsRepository, qiID string, passed bool, unitCost int64, operator string) (*db.QualityInspection, *db.JournalEntry, error) {
	if ops == nil || qiID == "" {
		return nil, nil, errors.New("ops repository and qi_id are required")
	}
	if operator == "" {
		operator = "qms_inspector"
	}

	status := "FAILED"
	disposition := "SCRAP"
	if passed {
		status = "PASSED"
		disposition = "AVAILABLE"
	}

	// First transition inspection record from QUARANTINE
	qi, err := ops.CompleteQualityInspection(ctx, qiID, status, disposition, "", operator)
	if err != nil {
		return nil, nil, err
	}

	if passed {
		inv, err := s.repo.Restock(ctx, qi.ItemID, qi.WarehouseID, qi.Quantity, operator)
		if err != nil {
			return nil, nil, err
		}
		s.logTransaction(ctx, qi.ItemID, qi.WarehouseID, db.TxTypeInbound, qi.Quantity, inv.Quantity, operator, "QMS-PASS:"+qi.ID)
		return qi, nil, nil
	}

	var je *db.JournalEntry
	if unitCost > 0 && s.postingEngine != nil {
		scrapLoss := int64(qi.Quantity) * unitCost
		jeID := id.NewWithPrefix("je_")
		je = &db.JournalEntry{
			ID:          jeID,
			Description: fmt.Sprintf("QMS Scrap Loss %s (%s x%d)", qi.ID, qi.ItemID, qi.Quantity),
			TotalAmount: scrapLoss,
			CreatedBy:   operator,
			UpdatedBy:   operator,
		}
		lines := []*db.JournalLine{
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "5020", AccountName: "품질폐기손실", DebitAmount: scrapLoss, CreatedBy: operator, UpdatedBy: operator},
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1200", AccountName: "재고자산", CreditAmount: scrapLoss, CreatedBy: operator, UpdatedBy: operator},
		}
		if err := s.postingEngine.Post(ctx, db.PostingRequest{
			ActorID: operator,
			Entry:   je,
			Lines:   lines,
		}); err != nil {
			return nil, nil, err
		}
		qi.JournalEntryID = je.ID
	}
	return qi, je, nil
}
