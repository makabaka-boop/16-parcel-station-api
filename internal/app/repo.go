package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

type scanner interface{ Scan(...any) error }

// archiveByIDSQL 通用软归档：将 archived 置 1
func archiveByIDSQL(ctx context.Context, db DBTX, table string, id int64) error {
	q := fmt.Sprintf(`UPDATE %s SET archived=1,updated_at=? WHERE id=? AND archived=0`, table)
	res, err := db.ExecContext(ctx, q, nowTS(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	return nil
}

// paginatedList 通用分页查询：countSQL 返回总数，listSQL 返回行，scan 将每行解析为 T。
func paginatedList[T any](ctx context.Context, db DBTX, countSQL string, countArgs []any,
	listSQL string, listArgs []any, scan func(scanner) (T, error)) ([]T, int64, error) {
	var total int64
	if err := db.QueryRowContext(ctx, countSQL, countArgs...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := db.QueryContext(ctx, listSQL, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, v)
	}
	return out, total, rows.Err()
}

// Residents
func residentCols() string { return "id,name,phone,room,archived,created_at,updated_at" }

func scanResident(s scanner) (*Resident, error) {
	r := &Resident{}
	var archived int
	var created, updated string
	if err := s.Scan(&r.ID, &r.Name, &r.Phone, &r.Room, &archived, &created, &updated); err != nil {
		return nil, err
	}
	r.Archived = archived != 0
	r.CreatedAt = parseTS(created)
	r.UpdatedAt = parseTS(updated)
	return r, nil
}

func getResidentByID(ctx context.Context, db DBTX, id int64) (*Resident, error) {
	return scanResident(db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s FROM residents WHERE id=?`, residentCols()), id))
}

func createResident(ctx context.Context, db DBTX, r *Resident) error {
	now := nowTS()
	res, err := db.ExecContext(ctx, `INSERT INTO residents(name,phone,room,archived,created_at,updated_at) VALUES(?,?,?,0,?,?)`, r.Name, r.Phone, r.Room, now, now)
	if err != nil {
		return err
	}
	r.ID, _ = res.LastInsertId()
	r.Archived = false
	r.CreatedAt = parseTS(now)
	r.UpdatedAt = r.CreatedAt
	return nil
}

func updateResident(ctx context.Context, db DBTX, r *Resident) error {
	now := nowTS()
	res, err := db.ExecContext(ctx, `UPDATE residents SET name=?,phone=?,room=?,updated_at=? WHERE id=? AND archived=0`, r.Name, r.Phone, r.Room, now, r.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	r.UpdatedAt = parseTS(now)
	return nil
}

func archiveResident(ctx context.Context, db DBTX, id int64) error {
	return archiveByIDSQL(ctx, db, "residents", id)
}

func listResidents(ctx context.Context, db DBTX, page, pageSize int) ([]*Resident, int64, error) {
	return paginatedList(ctx, db,
		`SELECT COUNT(*) FROM residents WHERE archived=0`, nil,
		fmt.Sprintf(`SELECT %s FROM residents WHERE archived=0 ORDER BY id DESC LIMIT ? OFFSET ?`, residentCols()),
		[]any{pageSize, (page - 1) * pageSize}, scanResident)
}

// Couriers
func courierCols() string { return "id,name,code,contact,phone,archived,created_at,updated_at" }

func scanCourier(s scanner) (*CourierCompany, error) {
	c := &CourierCompany{}
	var archived int
	var created, updated string
	if err := s.Scan(&c.ID, &c.Name, &c.Code, &c.Contact, &c.Phone, &archived, &created, &updated); err != nil {
		return nil, err
	}
	c.Archived = archived != 0
	c.CreatedAt = parseTS(created)
	c.UpdatedAt = parseTS(updated)
	return c, nil
}

func getCourierByID(ctx context.Context, db DBTX, id int64) (*CourierCompany, error) {
	return scanCourier(db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s FROM courier_companies WHERE id=?`, courierCols()), id))
}

func createCourier(ctx context.Context, db DBTX, c *CourierCompany) error {
	now := nowTS()
	res, err := db.ExecContext(ctx, `INSERT INTO courier_companies(name,code,contact,phone,archived,created_at,updated_at) VALUES(?,?,?,?,0,?,?)`, c.Name, c.Code, c.Contact, c.Phone, now, now)
	if err != nil {
		return err
	}
	c.ID, _ = res.LastInsertId()
	c.Archived = false
	c.CreatedAt = parseTS(now)
	c.UpdatedAt = c.CreatedAt
	return nil
}

func updateCourier(ctx context.Context, db DBTX, c *CourierCompany) error {
	now := nowTS()
	res, err := db.ExecContext(ctx, `UPDATE courier_companies SET name=?,code=?,contact=?,phone=?,updated_at=? WHERE id=? AND archived=0`, c.Name, c.Code, c.Contact, c.Phone, now, c.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	c.UpdatedAt = parseTS(now)
	return nil
}

func archiveCourier(ctx context.Context, db DBTX, id int64) error {
	return archiveByIDSQL(ctx, db, "courier_companies", id)
}

func listCouriers(ctx context.Context, db DBTX, page, pageSize int, includeArchived bool) ([]*CourierCompany, int64, error) {
	cond := "archived=0"
	if includeArchived {
		cond = "1=1"
	}
	return paginatedList(ctx, db,
		fmt.Sprintf(`SELECT COUNT(*) FROM courier_companies WHERE %s`, cond), nil,
		fmt.Sprintf(`SELECT %s FROM courier_companies WHERE %s ORDER BY id ASC LIMIT ? OFFSET ?`, courierCols(), cond),
		[]any{pageSize, (page - 1) * pageSize}, scanCourier)
}

// Shelves
func shelfCols() string { return "id,code,name,capacity,used,enabled,archived,created_at,updated_at" }

func scanShelf(s scanner) (*Shelf, error) {
	sh := &Shelf{}
	var enabled, archived int
	var created, updated string
	if err := s.Scan(&sh.ID, &sh.Code, &sh.Name, &sh.Capacity, &sh.Used, &enabled, &archived, &created, &updated); err != nil {
		return nil, err
	}
	sh.Enabled = enabled != 0
	sh.Archived = archived != 0
	sh.CreatedAt = parseTS(created)
	sh.UpdatedAt = parseTS(updated)
	return sh, nil
}

func getShelfByID(ctx context.Context, db DBTX, id int64) (*Shelf, error) {
	return scanShelf(db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s FROM shelves WHERE id=?`, shelfCols()), id))
}

func getShelfForUpdate(ctx context.Context, db DBTX, id int64) (*Shelf, error) {
	return getShelfByID(ctx, db, id)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func createShelf(ctx context.Context, db DBTX, sh *Shelf) error {
	now := nowTS()
	res, err := db.ExecContext(ctx, `INSERT INTO shelves(code,name,capacity,used,enabled,archived,created_at,updated_at) VALUES(?,?,?,0,?,0,?,?)`, sh.Code, sh.Name, sh.Capacity, boolToInt(sh.Enabled), now, now)
	if err != nil {
		return err
	}
	sh.ID, _ = res.LastInsertId()
	sh.Used = 0
	sh.Archived = false
	sh.CreatedAt = parseTS(now)
	sh.UpdatedAt = sh.CreatedAt
	return nil
}

func updateShelf(ctx context.Context, db DBTX, sh *Shelf) error {
	now := nowTS()
	res, err := db.ExecContext(ctx, `UPDATE shelves SET code=?,name=?,capacity=?,enabled=?,updated_at=? WHERE id=? AND archived=0`, sh.Code, sh.Name, sh.Capacity, boolToInt(sh.Enabled), now, sh.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	sh.UpdatedAt = parseTS(now)
	return nil
}

func archiveShelf(ctx context.Context, db DBTX, id int64) error {
	res, err := db.ExecContext(ctx, `UPDATE shelves SET archived=1,enabled=0,updated_at=? WHERE id=? AND archived=0 AND used=0`, nowTS(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	return nil
}

func listShelves(ctx context.Context, db DBTX, page, pageSize int) ([]*Shelf, int64, error) {
	return paginatedList(ctx, db,
		`SELECT COUNT(*) FROM shelves WHERE archived=0`, nil,
		fmt.Sprintf(`SELECT %s FROM shelves WHERE archived=0 ORDER BY id ASC LIMIT ? OFFSET ?`, shelfCols()),
		[]any{pageSize, (page - 1) * pageSize}, scanShelf)
}

// incShelfUsed 调整货架已用容量
func incShelfUsed(ctx context.Context, db DBTX, id int64, delta int) error {
	res, err := db.ExecContext(ctx, `UPDATE shelves SET used=used+?, updated_at=? WHERE id=?`, delta, nowTS(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	return nil
}

// Parcels
func parcelCols() string {
	return "p.id,p.waybill_no,p.resident_id,p.courier_id,p.shelf_id,p.recipient_name,p.recipient_phone,p.pickup_code,p.status,p.stored_at,p.picked_at,p.pickup_terminal,p.pickup_operator,p.return_reason,p.archived,p.created_at,p.updated_at"
}

func scanParcel(s scanner) (*Parcel, error) {
	p := &Parcel{}
	var residentID, courierID, shelfID sql.NullInt64
	var pickedAt sql.NullString
	var terminal, operator, reason sql.NullString
	var stored, created, updated string
	if err := s.Scan(
		&p.ID, &p.WaybillNo, &residentID, &courierID, &shelfID,
		&p.RecipientName, &p.RecipientPhone, &p.PickupCode, &p.Status, &stored, &pickedAt,
		&terminal, &operator, &reason, &p.Archived, &created, &updated,
	); err != nil {
		return nil, err
	}
	if residentID.Valid {
		rid := residentID.Int64
		p.ResidentID = &rid
	}
	if courierID.Valid {
		cid := courierID.Int64
		p.CourierID = &cid
	}
	if shelfID.Valid {
		sid := shelfID.Int64
		p.ShelfID = &sid
	}
	if pickedAt.Valid && pickedAt.String != "" {
		t := parseTS(pickedAt.String)
		p.PickedAt = &t
	}
	p.StoredAt = parseTS(stored)
	p.CreatedAt = parseTS(created)
	p.UpdatedAt = parseTS(updated)
	p.PickupTerminal = terminal.String
	p.PickupOperator = operator.String
	p.ReturnReason = reason.String
	return p, nil
}

func getParcelByID(ctx context.Context, db DBTX, id int64) (*Parcel, error) {
	q := fmt.Sprintf(`SELECT %s FROM parcels p WHERE p.id=?`, parcelCols())
	return scanParcel(db.QueryRowContext(ctx, q, id))
}

// getParcelForUpdate 事务内按 id 取出包裹（与 getShelfForUpdate 对称，便于行级读取语义）
func getParcelForUpdate(ctx context.Context, db DBTX, id int64) (*Parcel, error) {
	return getParcelByID(ctx, db, id)
}

func getParcelByWaybill(ctx context.Context, db DBTX, waybill string) (*Parcel, error) {
	q := fmt.Sprintf(`SELECT %s FROM parcels p WHERE p.waybill_no=?`, parcelCols())
	return scanParcel(db.QueryRowContext(ctx, q, waybill))
}

// parcelFilter 包裹列表筛选条件
type parcelFilter struct {
	WaybillNo  string
	PhoneLast4 string
	CourierID  int64
	ShelfID    int64
	StoredDate string // YYYY-MM-DD
	Status     string
}

func listParcels(ctx context.Context, db DBTX, f parcelFilter, page, pageSize int) ([]*Parcel, int64, error) {
	var (
		sb   strings.Builder
		args []any
	)
	sb.WriteString("1=1")
	if f.WaybillNo != "" {
		sb.WriteString(" AND p.waybill_no LIKE ?")
		args = append(args, "%"+f.WaybillNo+"%")
	}
	if f.PhoneLast4 != "" {
		sb.WriteString(" AND p.recipient_phone LIKE ?")
		args = append(args, "%"+f.PhoneLast4)
	}
	if f.CourierID != 0 {
		sb.WriteString(" AND p.courier_id=?")
		args = append(args, f.CourierID)
	}
	if f.ShelfID != 0 {
		sb.WriteString(" AND p.shelf_id=?")
		args = append(args, f.ShelfID)
	}
	if f.StoredDate != "" {
		sb.WriteString(" AND date(p.stored_at)=?")
		args = append(args, f.StoredDate)
	}
	if f.Status != "" {
		sb.WriteString(" AND p.status=?")
		args = append(args, f.Status)
	}
	cond := sb.String()

	var total int64
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM parcels p WHERE %s`, cond), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := db.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM parcels p WHERE %s ORDER BY p.id DESC LIMIT ? OFFSET ?`, parcelCols(), cond), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*Parcel
	for rows.Next() {
		p, err := scanParcel(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

// =============================================================================
// Pickup records
// =============================================================================

func pickupCols() string {
	return "pr.id,pr.parcel_id,pr.waybill_no,pr.pickup_code,pr.pickup_time,pr.terminal,pr.operator,pr.created_at"
}

func listPickupRecords(ctx context.Context, db DBTX, parcelID int64, page, pageSize int) ([]*PickupRecord, int64, error) {
	cond := "1=1"
	args := []any{}
	if parcelID != 0 {
		cond = "pr.parcel_id=?"
		args = append(args, parcelID)
	}
	var total int64
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM pickup_records pr WHERE %s`, cond), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	q := fmt.Sprintf(`SELECT %s FROM pickup_records pr WHERE %s ORDER BY pr.id DESC LIMIT ? OFFSET ?`, pickupCols(), cond)
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*PickupRecord
	for rows.Next() {
		pr := &PickupRecord{}
		var terminal, operator sql.NullString
		var picked, created string
		if err := rows.Scan(&pr.ID, &pr.ParcelID, &pr.WaybillNo, &pr.PickupCode, &picked, &terminal, &operator, &created); err != nil {
			return nil, 0, err
		}
		pr.PickupTime = parseTS(picked)
		pr.CreatedAt = parseTS(created)
		pr.Terminal = terminal.String
		pr.Operator = operator.String
		out = append(out, pr)
	}
	return out, total, rows.Err()
}

// =============================================================================
// Operation logs
// =============================================================================

func listLogs(ctx context.Context, db DBTX, targetType string, targetID int64, page, pageSize int) ([]*OperationLog, int64, error) {
	cond := "1=1"
	args := []any{}
	if targetType != "" {
		cond = "target_type=?"
		args = append(args, targetType)
		if targetID != 0 {
			cond += " AND target_id=?"
			args = append(args, targetID)
		}
	}
	var total int64
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM operation_logs WHERE %s`, cond), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := db.QueryContext(ctx,
		fmt.Sprintf(`SELECT id,action,target_type,target_id,detail,operator,created_at FROM operation_logs WHERE %s ORDER BY id DESC LIMIT ? OFFSET ?`, cond), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*OperationLog
	for rows.Next() {
		l := &OperationLog{}
		var targetID sql.NullInt64
		var detail, operator sql.NullString
		var created string
		if err := rows.Scan(&l.ID, &l.Action, &l.TargetType, &targetID, &detail, &operator, &created); err != nil {
			return nil, 0, err
		}
		if targetID.Valid {
			tid := targetID.Int64
			l.TargetID = &tid
		}
		l.Detail = detail.String
		l.Operator = operator.String
		l.CreatedAt = parseTS(created)
		out = append(out, l)
	}
	return out, total, rows.Err()
}

func errIsUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
