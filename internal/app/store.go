package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	_ "modernc.org/sqlite"
)

// DBTX 既能接受 *sql.DB 也能接受 *sql.Tx，便于在事务内复用查询逻辑。
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Store 封装数据库连接与事务辅助。
type Store struct {
	db *sql.DB
}

// Open 打开 SQLite 数据库并完成建表与种子数据初始化。
func Open(dbPath string) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite 写串行化，避免 "database is locked"。
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	s := &Store{db: db}
	if err := s.Migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.SeedCouriers(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.SeedNotifyTemplates(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) DB() *sql.DB { return s.db }

// Ping 数据库连通性
func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

// Close 关闭数据库
func (s *Store) Close() error { return s.db.Close() }

// WithTx 在事务内执行 fn，发生错误自动回滚。fn 内的所有 DB 操作应使用传入的 tx。
func (s *Store) WithTx(ctx context.Context, fn func(tx DBTX) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	committed = true
	return nil
}

// Migrate 自动建表
func (s *Store) Migrate(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS residents(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			phone TEXT NOT NULL,
			room TEXT NOT NULL DEFAULT '',
			archived INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS courier_companies(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			code TEXT NOT NULL,
			contact TEXT NOT NULL DEFAULT '',
			phone TEXT NOT NULL DEFAULT '',
			archived INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS shelves(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL DEFAULT '',
			capacity INTEGER NOT NULL DEFAULT 0,
			used INTEGER NOT NULL DEFAULT 0,
			enabled INTEGER NOT NULL DEFAULT 1,
			archived INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS parcels(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			waybill_no TEXT NOT NULL UNIQUE,
			resident_id INTEGER,
			courier_id INTEGER,
			shelf_id INTEGER,
			recipient_name TEXT NOT NULL,
			recipient_phone TEXT NOT NULL,
			pickup_code TEXT NOT NULL,
			status TEXT NOT NULL,
			stored_at TEXT NOT NULL,
			picked_at TEXT,
			pickup_terminal TEXT,
			pickup_operator TEXT,
			return_reason TEXT,
			archived INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_parcels_status ON parcels(status)`,
		`CREATE INDEX IF NOT EXISTS idx_parcels_phone ON parcels(recipient_phone)`,
		`CREATE INDEX IF NOT EXISTS idx_parcels_stored ON parcels(stored_at)`,
		`CREATE TABLE IF NOT EXISTS pickup_records(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			parcel_id INTEGER NOT NULL,
			waybill_no TEXT NOT NULL,
			pickup_code TEXT NOT NULL,
			pickup_time TEXT NOT NULL,
			terminal TEXT,
			operator TEXT,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_pickup_parcel ON pickup_records(parcel_id)`,
		`CREATE TABLE IF NOT EXISTS operation_logs(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			action TEXT NOT NULL,
			target_type TEXT NOT NULL,
			target_id INTEGER,
			detail TEXT,
			operator TEXT,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_logs_target ON operation_logs(target_type, target_id)`,
		`CREATE TABLE IF NOT EXISTS parcel_status_history(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			parcel_id INTEGER NOT NULL,
			from_status TEXT NOT NULL,
			to_status TEXT NOT NULL,
			reason TEXT,
			operator TEXT,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_history_parcel ON parcel_status_history(parcel_id)`,
		// 通知模板
		`CREATE TABLE IF NOT EXISTS notify_templates(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			type TEXT NOT NULL,
			channel TEXT NOT NULL DEFAULT 'sms',
			title TEXT NOT NULL DEFAULT '',
			content TEXT NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 1,
			archived INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		// 通知任务：同一包裹同一通知类型每日唯一（由 UNIQUE 约束保障，防并发重复生成）
		`CREATE TABLE IF NOT EXISTS notify_tasks(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			parcel_id INTEGER NOT NULL,
			template_id INTEGER NOT NULL,
			type TEXT NOT NULL,
			channel TEXT NOT NULL DEFAULT 'sms',
			title TEXT NOT NULL DEFAULT '',
			content TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			fail_reason TEXT,
			retry_count INTEGER NOT NULL DEFAULT 0,
			notify_date TEXT NOT NULL,
			sent_at TEXT,
			operator TEXT,
			waybill_no TEXT NOT NULL DEFAULT '',
			recipient_name TEXT NOT NULL DEFAULT '',
			recipient_phone TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE(parcel_id, type, notify_date)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_notify_tasks_status ON notify_tasks(status)`,
		`CREATE INDEX IF NOT EXISTS idx_notify_tasks_date ON notify_tasks(notify_date)`,
		`CREATE INDEX IF NOT EXISTS idx_notify_tasks_parcel ON notify_tasks(parcel_id)`,
		// 发送记录：每次发送尝试一条
		`CREATE TABLE IF NOT EXISTS notify_send_records(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id INTEGER NOT NULL,
			parcel_id INTEGER NOT NULL,
			channel TEXT NOT NULL DEFAULT 'sms',
			phone TEXT NOT NULL,
			status TEXT NOT NULL,
			reason TEXT,
			attempt INTEGER NOT NULL DEFAULT 1,
			sent_at TEXT,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_notify_send_task ON notify_send_records(task_id)`,
		`CREATE INDEX IF NOT EXISTS idx_notify_send_date ON notify_send_records(date(created_at))`,
	}
	for _, q := range stmts {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	return nil
}

// SeedCouriers 写入示例快递公司（已存在则跳过）
func (s *Store) SeedCouriers(ctx context.Context) error {
	var n int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM courier_companies`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	samples := []CourierCompany{
		{Name: "顺丰速运", Code: "SF", Contact: "顺丰客服", Phone: "95338"},
		{Name: "中通快递", Code: "ZTO", Contact: "中通客服", Phone: "95311"},
		{Name: "圆通速递", Code: "YTO", Contact: "圆通客服", Phone: "95554"},
		{Name: "韵达快递", Code: "YD", Contact: "韵达客服", Phone: "95546"},
		{Name: "申通快递", Code: "STO", Contact: "申通客服", Phone: "95543"},
		{Name: "京东物流", Code: "JD", Contact: "京东客服", Phone: "950616"},
		{Name: "极兔速递", Code: "JT", Contact: "极兔客服", Phone: "956021"},
		{Name: "中国邮政", Code: "EMS", Contact: "邮政客服", Phone: "11183"},
	}
	now := nowTS()
	for _, c := range samples {
		if _, err := s.db.ExecContext(ctx,
			`INSERT INTO courier_companies(name,code,contact,phone,archived,created_at,updated_at) VALUES(?,?,?,?,0,?,?)`,
			c.Name, c.Code, c.Contact, c.Phone, now, now); err != nil {
			return fmt.Errorf("seed courier %s: %w", c.Code, err)
		}
	}
	return nil
}

// SeedNotifyTemplates 写入默认通知模板（已存在则跳过）
func (s *Store) SeedNotifyTemplates(ctx context.Context) error {
	var n int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notify_templates`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	samples := []NotifyTemplate{
		{
			Code: "SMS_FIRST", Name: "入库取件通知", Type: NotifyTypeFirst, Channel: NotifyChannelSMS,
			Title:   "您的包裹已到站",
			Content: "【社区驿站】{{recipient_name}}您好，您的包裹（运单号 {{waybill_no}}）已到站，取件码 {{pickup_code}}，请尽快取件。",
			Enabled: true,
		},
		{
			Code: "SMS_REMINDER", Name: "超时未取提醒", Type: NotifyTypeReminder, Channel: NotifyChannelSMS,
			Title:   "包裹取件提醒",
			Content: "【社区驿站】{{recipient_name}}您好，您的包裹（运单号 {{waybill_no}}）已到站多日未取，取件码 {{pickup_code}}，请尽快取件，逾期将退回。",
			Enabled: true,
		},
	}
	now := nowTS()
	for _, t := range samples {
		if _, err := s.db.ExecContext(ctx,
			`INSERT INTO notify_templates(code,name,type,channel,title,content,enabled,archived,created_at,updated_at) VALUES(?,?,?,?,?,?,1,0,?,?)`,
			t.Code, t.Name, t.Type, t.Channel, t.Title, t.Content, now, now); err != nil {
			return fmt.Errorf("seed notify template %s: %w", t.Code, err)
		}
	}
	return nil
}

// ---- repository helpers ----

var errNoRows = errors.New("no rows")

func logOperation(ctx context.Context, db DBTX, action, targetType string, targetID int64, detail, operator string) error {
	_, err := db.ExecContext(ctx,
		`INSERT INTO operation_logs(action,target_type,target_id,detail,operator,created_at) VALUES(?,?,?,?,?,?)`,
		action, targetType, targetID, detail, operator, nowTS())
	return err
}

func addStatusHistory(ctx context.Context, db DBTX, parcelID int64, from, to, reason, operator string) error {
	_, err := db.ExecContext(ctx,
		`INSERT INTO parcel_status_history(parcel_id,from_status,to_status,reason,operator,created_at) VALUES(?,?,?,?,?,?)`,
		parcelID, from, to, reason, operator, nowTS())
	return err
}
