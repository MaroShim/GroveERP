package db

import "time"

// WorkCenter represents a manufacturing work center with daily capacity constraints (Scenario 22).
type WorkCenter struct {
	ID                string    `json:"id"`
	Code              string    `json:"code"`
	Name              string    `json:"name"`
	ScheduleDate      string    `json:"schedule_date"`
	DailyCapacityMins int32     `json:"daily_capacity_mins"`
	ScheduledMins     int32     `json:"scheduled_mins"`
	CreatedAt         time.Time `json:"created_at"`
	CreatedBy         string    `json:"created_by"`
	UpdatedAt         time.Time `json:"updated_at"`
	UpdatedBy         string    `json:"updated_by"`
}

// WBSProject tracks project costs and percentage-of-completion (POC) revenue recognition (Scenario 23).
type WBSProject struct {
	ID                 string    `json:"id"`
	Code               string    `json:"code"`
	Name               string    `json:"name"`
	ContractAmount     int64     `json:"contract_amount"`
	EstimatedTotalCost int64     `json:"estimated_total_cost"`
	ActualCost         int64     `json:"actual_cost"`
	RecognizedRevenue  int64     `json:"recognized_revenue"`
	Status             string    `json:"status"` // "ACTIVE", "COMPLETED"
	CreatedAt          time.Time `json:"created_at"`
	CreatedBy          string    `json:"created_by"`
	UpdatedAt          time.Time `json:"updated_at"`
	UpdatedBy          string    `json:"updated_by"`
}

// QualityInspection tracks QMS quarantine holds and pass/fail disposition (Scenario 24).
type QualityInspection struct {
	ID             string    `json:"id"`
	InspectionType string    `json:"inspection_type"` // "IQC", "OQC"
	ItemID         string    `json:"item_id"`
	WarehouseID    string    `json:"warehouse_id"`
	Quantity       int32     `json:"quantity"`
	Status         string    `json:"status"`      // "QUARANTINE", "PASSED", "FAILED"
	Disposition    string    `json:"disposition"` // "AVAILABLE", "SCRAP", "RETURN"
	JournalEntryID string    `json:"journal_entry_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	CreatedBy      string    `json:"created_by"`
	UpdatedAt      time.Time `json:"updated_at"`
	UpdatedBy      string    `json:"updated_by"`
}

// SubscriptionContract tracks deferred revenue recognition over contract months (Scenario 25).
type SubscriptionContract struct {
	ID               string    `json:"id"`
	CustomerID       string    `json:"customer_id"`
	TotalAmount      int64     `json:"total_amount"`
	TotalMonths      int32     `json:"total_months"`
	RecognizedMonths int32     `json:"recognized_months"`
	DeferredBalance  int64     `json:"deferred_balance"`
	MonthlyAmount    int64     `json:"monthly_amount"`
	Status           string    `json:"status"` // "ACTIVE", "COMPLETED"
	CreatedAt        time.Time `json:"created_at"`
	CreatedBy        string    `json:"created_by"`
	UpdatedAt        time.Time `json:"updated_at"`
	UpdatedBy        string    `json:"updated_by"`
}
