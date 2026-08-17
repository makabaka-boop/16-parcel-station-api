package app

import "time"

// Parcel status constants.
const (
	StatusStored   = "stored"   // 已入库待取件
	StatusPicked   = "picked"   // 已取件核销
	StatusReturned = "returned" // 已退回快递公司
	StatusStranded = "stranded" // 滞留
)

// Audit order status constants. 盘点单状态
const (
	AuditDraft     = "draft"     // 盘点进行中（可登记实物）
	AuditSubmitted = "submitted" // 已提交，差异已识别待确认
	AuditConfirmed = "confirmed" // 已确认，差异处理完毕，不得再修改
)

// Audit scope constants. 盘点范围
const (
	AuditScopeSingle = "single" // 单货架
	AuditScopeAll    = "all"    // 全部货架
)

// Discrepancy type constants. 差异类型
const (
	DiscMissing       = "missing"        // 系统有实物无
	DiscExtra         = "extra"          // 实物有系统无
	DiscShelfMismatch = "shelf_mismatch" // 货架位置不一致
)

// Discrepancy status constants.
const (
	DiscPending  = "pending"  // 待处理
	DiscResolved = "resolved" // 已处理
)

// Discrepancy resolution action constants. 差异处理动作
const (
	ActionMove            = "move"             // 移架：将包裹移至目标货架
	ActionCorrectCapacity = "correct_capacity" // 更正货架占用：按实际盘点数量修正 used
	ActionMarkException   = "mark_exception"   // 登记包裹异常：标记关联包裹滞留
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

// AuditOrder 盘点单
type AuditOrder struct {
	ID            int64      `json:"id"`
	Code          string     `json:"code"`
	Scope         string     `json:"scope"`  // single | all
	Status        string     `json:"status"` // draft | submitted | confirmed
	ShelfID       *int64     `json:"shelf_id,omitempty"`
	ShelfCode     string     `json:"shelf_code,omitempty"`
	ShelfSnapshot string     `json:"shelf_snapshot,omitempty"` // JSON 快照：货架占用数量
	ParcelCount   int        `json:"parcel_count"`             // 快照包裹数（系统在架）
	MatchedCount  int        `json:"matched_count"`            // 一致
	MissingCount  int        `json:"missing_count"`            // 系统有实物无
	ExtraCount    int        `json:"extra_count"`              // 实物有系统无
	MismatchCount int        `json:"mismatch_count"`           // 货架位置不一致
	ResolvedCount int        `json:"resolved_count"`           // 已处理差异
	PendingCount  int        `json:"pending_count"`            // 未处理差异
	Operator      string     `json:"operator,omitempty"`       // 创建人
	SubmittedBy   string     `json:"submitted_by,omitempty"`
	SubmittedAt   *time.Time `json:"submitted_at,omitempty"`
	ConfirmedBy   string     `json:"confirmed_by,omitempty"`
	ConfirmedAt   *time.Time `json:"confirmed_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// AuditItem 盘点明细（含系统快照与实物登记）
type AuditItem struct {
	ID                int64     `json:"id"`
	AuditID           int64     `json:"audit_id"`
	ParcelID          *int64    `json:"parcel_id,omitempty"` // NULL 表示系统无此包裹（实物有系统无）
	WaybillNo         string    `json:"waybill_no"`
	SnapshotShelfID   *int64    `json:"snapshot_shelf_id,omitempty"`
	SnapshotShelfCode string    `json:"snapshot_shelf_code,omitempty"`
	HasPhysical       bool      `json:"has_physical"` // 是否登记到实物
	ActualShelfID     *int64    `json:"actual_shelf_id,omitempty"`
	ActualShelfCode   string    `json:"actual_shelf_code,omitempty"`
	DiscrepancyType   string    `json:"discrepancy_type,omitempty"` // "" | missing | extra | shelf_mismatch
	CreatedAt         time.Time `json:"created_at"`
}

// DiscrepancyRecord 差异处理记录
type DiscrepancyRecord struct {
	ID           int64      `json:"id"`
	AuditID      int64      `json:"audit_id"`
	AuditItemID  int64      `json:"audit_item_id"`
	ParcelID     *int64     `json:"parcel_id,omitempty"`
	Type         string     `json:"type"`             // missing | extra | shelf_mismatch
	Status       string     `json:"status"`           // pending | resolved
	Action       string     `json:"action,omitempty"` // move_shelf | correct_usage | register_anomaly
	ActionDetail string     `json:"action_detail,omitempty"`
	Operator     string     `json:"operator,omitempty"`
	ResolvedAt   *time.Time `json:"resolved_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`

	// joined display fields
	WaybillNo         string `json:"waybill_no,omitempty"`
	SnapshotShelfCode string `json:"snapshot_shelf_code,omitempty"`
	ActualShelfCode   string `json:"actual_shelf_code,omitempty"`
}
