package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// isNoRows 判断是否为「无数据行」错误
func isNoRows(err error) bool {
	return errors.Is(err, sql.ErrNoRows) || errors.Is(err, errNoRows)
}

// shelfIDVal 返回包裹所在货架 id（无则 0）
func (p *Parcel) shelfIDVal() int64 {
	if p.ShelfID != nil {
		return *p.ShelfID
	}
	return 0
}

func insertParcel(ctx context.Context, db DBTX, p *Parcel) error {
	now := nowTS()
	if p.StoredAt.IsZero() {
		p.StoredAt = parseTS(now)
	}
	var residentID, courierID, shelfID any
	if p.ResidentID != nil {
		residentID = *p.ResidentID
	}
	if p.CourierID != nil {
		courierID = *p.CourierID
	}
	if p.ShelfID != nil {
		shelfID = *p.ShelfID
	}
	res, err := db.ExecContext(ctx, `INSERT INTO parcels(
		waybill_no,resident_id,courier_id,shelf_id,recipient_name,recipient_phone,
		pickup_code,status,stored_at,picked_at,pickup_terminal,pickup_operator,
		return_reason,archived,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,NULL,?,?,?,0,?,?)`,
		p.WaybillNo, residentID, courierID, shelfID, p.RecipientName, p.RecipientPhone,
		p.PickupCode, p.Status, formatTS(p.StoredAt), p.PickupTerminal, p.PickupOperator,
		p.ReturnReason, now, now)
	if err != nil {
		return err
	}
	p.ID, _ = res.LastInsertId()
	p.CreatedAt = parseTS(now)
	p.UpdatedAt = p.CreatedAt
	return nil
}

func updateParcelMeta(ctx context.Context, db DBTX, p *Parcel) error {
	now := nowTS()
	var residentID, courierID any
	if p.ResidentID != nil {
		residentID = *p.ResidentID
	}
	if p.CourierID != nil {
		courierID = *p.CourierID
	}
	res, err := db.ExecContext(ctx,
		`UPDATE parcels SET recipient_name=?,recipient_phone=?,resident_id=?,courier_id=?,updated_at=? WHERE id=? AND archived=0`,
		p.RecipientName, p.RecipientPhone, residentID, courierID, now, p.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	p.UpdatedAt = parseTS(now)
	return nil
}

func archiveParcel(ctx context.Context, db DBTX, id int64) error {
	res, err := db.ExecContext(ctx, `UPDATE parcels SET archived=1,updated_at=? WHERE id=? AND archived=0`, nowTS(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	return nil
}

func getParcelByPickupCode(ctx context.Context, db DBTX, code string) (*Parcel, error) {
	q := fmt.Sprintf(`SELECT %s FROM parcels p WHERE p.pickup_code=? AND p.archived=0 ORDER BY p.id DESC LIMIT 1`, parcelCols())
	return scanParcel(db.QueryRowContext(ctx, q, code))
}

func pickupParcel(ctx context.Context, db DBTX, id int64, pickedAt string, terminal, operator string) error {
	now := nowTS()
	res, err := db.ExecContext(ctx,
		`UPDATE parcels SET status=?,picked_at=?,pickup_terminal=?,pickup_operator=?,updated_at=? WHERE id=? AND status<>? AND archived=0`,
		StatusPicked, pickedAt, terminal, operator, now, id, StatusPicked)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errf(CodeAlreadyPicked, "parcel already picked or archived")
	}
	return nil
}

func insertPickupRecord(ctx context.Context, db DBTX, rec *PickupRecord) error {
	now := nowTS()
	res, err := db.ExecContext(ctx,
		`INSERT INTO pickup_records(parcel_id,waybill_no,pickup_code,pickup_time,terminal,operator,created_at) VALUES(?,?,?,?,?,?,?)`,
		rec.ParcelID, rec.WaybillNo, rec.PickupCode, formatTS(rec.PickupTime), rec.Terminal, rec.Operator, now)
	if err != nil {
		return err
	}
	rec.ID, _ = res.LastInsertId()
	rec.CreatedAt = parseTS(now)
	return nil
}

// updateParcelShelf 更新包裹所在货架（移架），事务内复用
func updateParcelShelf(ctx context.Context, db DBTX, id, targetShelfID int64) error {
	now := nowTS()
	res, err := db.ExecContext(ctx, `UPDATE parcels SET shelf_id=?,updated_at=? WHERE id=? AND archived=0`, targetShelfID, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	return nil
}

func returnParcel(ctx context.Context, db DBTX, id int64, reason string) error {
	now := nowTS()
	res, err := db.ExecContext(ctx,
		`UPDATE parcels SET status=?,return_reason=?,updated_at=? WHERE id=? AND archived=0`,
		StatusReturned, reason, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	return nil
}

func markParcelStranded(ctx context.Context, db DBTX, id int64) error {
	now := nowTS()
	res, err := db.ExecContext(ctx,
		`UPDATE parcels SET status=?,updated_at=? WHERE id=? AND archived=0`,
		StatusStranded, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	return nil
}
