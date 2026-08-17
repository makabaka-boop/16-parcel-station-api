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
		// ---- 库存盘点模块（迭代二）----
		`CREATE TABLE IF NOT EXISTS audit_orders(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT NOT NULL UNIQUE,
			scope TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'draft',
			shelf_id INTEGER,
			shelf_snapshot TEXT NOT NULL DEFAULT '',
			parcel_count INTEGER NOT NULL DEFAULT 0,
			matched_count INTEGER NOT NULL DEFAULT 0,
			missing_count INTEGER NOT NULL DEFAULT 0,
			extra_count INTEGER NOT NULL DEFAULT 0,
			mismatch_count INTEGER NOT NULL DEFAULT 0,
			resolved_count INTEGER NOT NULL DEFAULT 0,
			pending_count INTEGER NOT NULL DEFAULT 0,
			operator TEXT NOT NULL DEFAULT '',
			submitted_by TEXT NOT NULL DEFAULT '',
			submitted_at TEXT,
			confirmed_by TEXT NOT NULL DEFAULT '',
			confirmed_at TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_status ON audit_orders(status)`,
		// 同一货架同一时间只能存在一张未结束盘点单（draft/submitted），DB 级防并发创建
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_audit_open_shelf ON audit_orders(shelf_id) WHERE shelf_id IS NOT NULL AND status IN ('draft','submitted')`,
		// 全部货架范围同一时间只能存在一张未结束盘点单
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_audit_open_all ON audit_orders(scope) WHERE shelf_id IS NULL AND status IN ('draft','submitted')`,
		// 盘点货架锁：同一货架同时只能被一张未结束盘点单锁定（DB 级防并发）。
		// 弥补 audit_orders 部分唯一索引无法阻止 all 盘点与覆盖货架的 single 盘点并存：
		// 创建盘点单事务内对快照包含的每个货架插入锁，shelf_id 唯一冲突即拒绝；
		// 盘点变 confirmed 时删除该 audit_id 全部锁。现有 audit_orders 索引保留不变。
		`CREATE TABLE IF NOT EXISTS audit_shelf_locks(
			audit_id INTEGER NOT NULL,
			shelf_id INTEGER NOT NULL,
			created_at TEXT NOT NULL,
			UNIQUE(shelf_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_locks_audit ON audit_shelf_locks(audit_id)`,
		`CREATE TABLE IF NOT EXISTS audit_items(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			audit_id INTEGER NOT NULL,
			parcel_id INTEGER,
			waybill_no TEXT NOT NULL,
			snapshot_shelf_id INTEGER,
			snapshot_shelf_code TEXT NOT NULL DEFAULT '',
			has_physical INTEGER NOT NULL DEFAULT 0,
			actual_shelf_id INTEGER,
			actual_shelf_code TEXT NOT NULL DEFAULT '',
			discrepancy_type TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_items_audit ON audit_items(audit_id)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_items_waybill ON audit_items(audit_id, waybill_no)`,
		`CREATE TABLE IF NOT EXISTS discrepancy_records(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			audit_id INTEGER NOT NULL,
			audit_item_id INTEGER NOT NULL,
			parcel_id INTEGER,
			type TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			action TEXT NOT NULL DEFAULT '',
			action_detail TEXT NOT NULL DEFAULT '',
			operator TEXT NOT NULL DEFAULT '',
			resolved_at TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_disc_audit ON discrepancy_records(audit_id)`,
		`CREATE INDEX IF NOT EXISTS idx_disc_status ON discrepancy_records(status)`,
	}
	for _, q := range stmts {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	if err := s.backfillAuditShelfLocks(ctx); err != nil {
		return fmt.Errorf("migrate audit shelf locks: %w", err)
	}
	return nil
}

// backfillAuditShelfLocks 为升级前已处于 draft/submitted 的盘点单补齐货架锁。
func (s *Store) backfillAuditShelfLocks(ctx context.Context) error {
	type openAudit struct {
		id            int64
		scope         string
		shelfID       sql.NullInt64
		shelfSnapshot string
	}

	return s.WithTx(ctx, func(tx DBTX) error {
		rows, err := tx.QueryContext(ctx,
			`SELECT id,scope,shelf_id,shelf_snapshot FROM audit_orders WHERE status IN ('draft','submitted') ORDER BY id ASC`)
		if err != nil {
			return err
		}
		var audits []openAudit
		for rows.Next() {
			var a openAudit
			if err := rows.Scan(&a.id, &a.scope, &a.shelfID, &a.shelfSnapshot); err != nil {
				rows.Close()
				return err
			}
			audits = append(audits, a)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil {
			return err
		}

		for _, a := range audits {
			var shelfIDs []int64
			switch {
			case a.scope == AuditScopeSingle && a.shelfID.Valid:
				shelfIDs = []int64{a.shelfID.Int64}
			case a.scope == AuditScopeAll && !a.shelfID.Valid:
				shelfIDs, err = parseShelfSnapshotIDs(a.shelfSnapshot)
				if err != nil {
					return fmt.Errorf("decode shelf snapshot for audit %d: %w", a.id, err)
				}
			default:
				return fmt.Errorf("audit %d has inconsistent scope %q and shelf_id", a.id, a.scope)
			}

			for _, shelfID := range shelfIDs {
				var lockedBy int64
				err := tx.QueryRowContext(ctx,
					`SELECT audit_id FROM audit_shelf_locks WHERE shelf_id=?`, shelfID).Scan(&lockedBy)
				switch {
				case err == nil && lockedBy == a.id:
					continue
				case err == nil:
					return fmt.Errorf("shelf %d is referenced by open audits %d and %d", shelfID, lockedBy, a.id)
				case !errors.Is(err, sql.ErrNoRows):
					return err
				}
				if _, err := tx.ExecContext(ctx,
					`INSERT INTO audit_shelf_locks(audit_id,shelf_id,created_at) VALUES(?,?,?)`,
					a.id, shelfID, nowTS()); err != nil {
					return err
				}
			}
		}
		return nil
	})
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
