package app

import "time"

// Parcel status constants.
const (
	StatusStored   = "stored"   // 已入库待取件
	StatusPicked   = "picked"   // 已取件核销
	StatusReturned = "returned" // 已退回快递公司
	StatusStranded = "stranded" // 滞留
)

// Resident 住户
type Resident struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Phone     string    `json:"phone"`
	Room      string    `json:"room"`
	Archived  bool      `json:"archived"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CourierCompany 快递公司
type CourierCompany struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Code      string    `json:"code"`
	Contact   string    `json:"contact"`
	Phone     string    `json:"phone"`
	Archived  bool      `json:"archived"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Shelf 货架
type Shelf struct {
	ID        int64     `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Capacity  int       `json:"capacity"`
	Used      int       `json:"used"`
	Enabled   bool      `json:"enabled"`
	Archived  bool      `json:"archived"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Parcel 包裹
type Parcel struct {
	ID             int64      `json:"id"`
	WaybillNo      string     `json:"waybill_no"`
	ResidentID     *int64     `json:"resident_id,omitempty"`
	CourierID      *int64     `json:"courier_id,omitempty"`
	ShelfID        *int64     `json:"shelf_id,omitempty"`
	RecipientName  string     `json:"recipient_name"`
	RecipientPhone string     `json:"recipient_phone"`
	PickupCode     string     `json:"pickup_code"`
	Status         string     `json:"status"`
	StoredAt       time.Time  `json:"stored_at"`
	PickedAt       *time.Time `json:"picked_at,omitempty"`
	PickupTerminal string     `json:"pickup_terminal,omitempty"`
	PickupOperator string     `json:"pickup_operator,omitempty"`
	ReturnReason   string     `json:"return_reason,omitempty"`
	Archived       bool       `json:"archived"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	// joined display fields
	ResidentName string `json:"resident_name,omitempty"`
	CourierName  string `json:"courier_name,omitempty"`
	ShelfCode    string `json:"shelf_code,omitempty"`
}

// PickupRecord 取件记录
type PickupRecord struct {
	ID         int64     `json:"id"`
	ParcelID   int64     `json:"parcel_id"`
	WaybillNo  string    `json:"waybill_no"`
	PickupCode string    `json:"pickup_code"`
	PickupTime time.Time `json:"pickup_time"`
	Terminal   string    `json:"terminal,omitempty"`
	Operator   string    `json:"operator,omitempty"`
	CreatedAt  time.Time `json:"created_at"`

	RecipientName  string `json:"recipient_name,omitempty"`
	RecipientPhone string `json:"recipient_phone,omitempty"`
}

// OperationLog 操作日志（审计）
type OperationLog struct {
	ID         int64     `json:"id"`
	Action     string    `json:"action"`
	TargetType string    `json:"target_type"`
	TargetID   *int64    `json:"target_id,omitempty"`
	Detail     string    `json:"detail,omitempty"`
	Operator   string    `json:"operator,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// ParcelStatusHistory 包裹状态历史
type ParcelStatusHistory struct {
	ID         int64     `json:"id"`
	ParcelID   int64     `json:"parcel_id"`
	FromStatus string    `json:"from_status"`
	ToStatus   string    `json:"to_status"`
	Reason     string    `json:"reason,omitempty"`
	Operator   string    `json:"operator,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}
