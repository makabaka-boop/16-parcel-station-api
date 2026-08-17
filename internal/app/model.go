package app

import "time"

// Parcel status constants.
const (
	StatusStored   = "stored"   // 已入库待取件
	StatusPicked   = "picked"   // 已取件核销
	StatusReturned = "returned" // 已退回快递公司
	StatusStranded = "stranded" // 滞留
)

// Notification type constants.
const (
	NotifyTypeFirst    = "first"    // 入库首次通知
	NotifyTypeReminder = "reminder" // 超时未取提醒
)

// Notification send status constants.
const (
	NotifyStatusPending = "pending" // 待发送
	NotifyStatusSuccess = "success" // 发送成功
	NotifyStatusFailed  = "failed"  // 发送失败
)

// Notification channel constants.
const (
	NotifyChannelSMS = "sms" // 短信
)

// canNotifyStatus 判断包裹状态是否仍可发起通知（待取或滞留）
func canNotifyStatus(s string) bool {
	return s == StatusStored || s == StatusStranded
}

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

// NotifyTemplate 通知模板
type NotifyTemplate struct {
	ID        int64     `json:"id"`
	Code      string    `json:"code"` // 模板编码，唯一
	Name      string    `json:"name"`
	Type      string    `json:"type"`    // first / reminder
	Channel   string    `json:"channel"` // sms
	Title     string    `json:"title"`
	Content   string    `json:"content"` // 支持占位符 {{waybill_no}} {{recipient_name}} {{pickup_code}} {{shelf_code}}
	Enabled   bool      `json:"enabled"`
	Archived  bool      `json:"archived"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// NotifyTask 通知任务（同一包裹同一通知类型每日仅一条，由数据库唯一约束保障）
type NotifyTask struct {
	ID             int64      `json:"id"`
	ParcelID       int64      `json:"parcel_id"`
	WaybillNo      string     `json:"waybill_no"`
	RecipientName  string     `json:"recipient_name"`
	RecipientPhone string     `json:"recipient_phone"` // 普通查询脱敏
	TemplateID     int64      `json:"template_id"`
	Type           string     `json:"type"`    // first / reminder
	Channel        string     `json:"channel"` // sms
	Title          string     `json:"title"`
	Content        string     `json:"content"`
	Status         string     `json:"status"` // pending / success / failed
	FailReason     string     `json:"fail_reason,omitempty"`
	RetryCount     int        `json:"retry_count"`
	NotifyDate     string     `json:"notify_date"` // YYYY-MM-DD，用于每日唯一
	SentAt         *time.Time `json:"sent_at,omitempty"`
	Operator       string     `json:"operator,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// NotifySendRecord 发送记录（每次发送尝试一条）
type NotifySendRecord struct {
	ID        int64      `json:"id"`
	TaskID    int64      `json:"task_id"`
	ParcelID  int64      `json:"parcel_id"`
	Channel   string     `json:"channel"`
	Phone     string     `json:"phone"`  // 普通查询脱敏
	Status    string     `json:"status"` // success / failed
	Reason    string     `json:"reason,omitempty"`
	Attempt   int        `json:"attempt"` // 第几次尝试
	SentAt    *time.Time `json:"sent_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}
