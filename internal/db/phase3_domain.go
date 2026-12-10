package db

import "time"

// BOMHeader represents a Bill of Materials header for a finished or semi-finished item.
type BOMHeader struct {
	ID            string     `json:"id"`
	ProductItemID string     `json:"product_item_id"`
	Version       string     `json:"version"`
	Status        string     `json:"status"` // "ACTIVE", "INACTIVE"
	Lines         []*BOMLine `json:"lines,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	CreatedBy     string     `json:"created_by"`
	UpdatedAt     time.Time  `json:"updated_at"`
	UpdatedBy     string     `json:"updated_by"`
}

// BOMLine represents a single component requirement per unit of parent product.
type BOMLine struct {
	ID              string    `json:"id"`
	BOMID           string    `json:"bom_id"`
	ComponentItemID string    `json:"component_item_id"`
	QuantityPerUnit int32     `json:"quantity_per_unit"`
	CreatedAt       time.Time `json:"created_at"`
	CreatedBy       string    `json:"created_by"`
	UpdatedAt       time.Time `json:"updated_at"`
	UpdatedBy       string    `json:"updated_by"`
}

// WorkOrder represents a manufacturing work order tracking WIP cost accumulation.
type WorkOrder struct {
	ID            string    `json:"id"`
	WONumber      string    `json:"wo_number"`
	ProductItemID string    `json:"product_item_id"`
	BOMID         string    `json:"bom_id"`
	PlannedQty    int32     `json:"planned_qty"`
	CompletedQty  int32     `json:"completed_qty"`
	WIPCost       int64     `json:"wip_cost"`
	Status        string    `json:"status"` // "PLANNED", "IN_PROGRESS", "COMPLETED"
	CreatedAt     time.Time `json:"created_at"`
	CreatedBy     string    `json:"created_by"`
	UpdatedAt     time.Time `json:"updated_at"`
	UpdatedBy     string    `json:"updated_by"`
}

// DepreciationMethod selects Straight-Line or Declining Balance depreciation.
type DepreciationMethod string

const (
	DeprStraightLine    DepreciationMethod = "STRAIGHT_LINE"
	DeprDecliningBal    DepreciationMethod = "DECLINING_BALANCE"
)

// FixedAsset represents a capitalized tangible asset with monthly depreciation tracking.
type FixedAsset struct {
	ID                      string             `json:"id"`
	AssetCode               string             `json:"asset_code"`
	Name                    string             `json:"name"`
	AcquisitionCost         int64              `json:"acquisition_cost"`
	SalvageValue            int64              `json:"salvage_value"`
	UsefulLifeMonths        int32              `json:"useful_life_months"`
	DepreciationMethod      DepreciationMethod `json:"depreciation_method"`
	AccumulatedDepreciation int64              `json:"accumulated_depreciation"`
	BookValue               int64              `json:"book_value"`
	Status                  string             `json:"status"` // "ACTIVE", "DISPOSED"
	CreatedAt               time.Time          `json:"created_at"`
	CreatedBy               string             `json:"created_by"`
	UpdatedAt               time.Time          `json:"updated_at"`
	UpdatedBy               string             `json:"updated_by"`
}

// InventoryLot tracks batch/lot expiration dates for FEFO outbound allocation.
type InventoryLot struct {
	ID           string    `json:"id"`
	ItemID       string    `json:"item_id"`
	LotNumber    string    `json:"lot_number"`
	WarehouseID  string    `json:"warehouse_id"`
	Quantity     int32     `json:"quantity"`
	RemainingQty int32     `json:"remaining_qty"`
	ExpiryDate   time.Time `json:"expiry_date"`
	ReceivedAt   time.Time `json:"received_at"`
	CreatedAt    time.Time `json:"created_at"`
	CreatedBy    string    `json:"created_by"`
	UpdatedAt    time.Time `json:"updated_at"`
	UpdatedBy    string    `json:"updated_by"`
}

// LotAllocation records outbound customer/order assignments per lot for Recall traceability.
type LotAllocation struct {
	ID          string    `json:"id"`
	LotID       string    `json:"lot_id"`
	ItemID      string    `json:"item_id"`
	OrderID     string    `json:"order_id"`
	CustomerID  string    `json:"customer_id"`
	Quantity    int32     `json:"quantity"`
	AllocatedAt time.Time `json:"allocated_at"`
	CreatedAt   time.Time `json:"created_at"`
	CreatedBy   string    `json:"created_by"`
	UpdatedAt   time.Time `json:"updated_at"`
	UpdatedBy   string    `json:"updated_by"`
}
