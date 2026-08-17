package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// =============================================================================
// Audit orders 盘点单
// =============================================================================

// auditFilter 盘点单列表筛选条件
type auditFilter struct {
	Status  string
	Scope   string
	ShelfID int64
}

func auditCols() string {
	return "id,code,scope,status,shelf_id,shelf_snapshot,parcel_count,matched_count,missing_count,extra_count,mismatch_count,resolved_count,pending_count,operator,submitted_by,submitted_at,confirmed_by,confirmed_at,created_at,updated_at"
}

func scanAudit(s scanner) (*AuditOrder, error) {
	a := &AuditOrder{}
	var shelfID sql.NullInt64
	var submittedAt, confirmedAt sql.NullString
	var submittedBy, confirmedBy sql.NullString
	var created, updated string
	if err := s.Scan(
		&a.ID, &a.Code, &a.Scope, &a.Status, &shelfID, &a.ShelfSnapshot,
		&a.ParcelCount, &a.MatchedCount, &a.MissingCount, &a.ExtraCount, &a.MismatchCount,
		&a.ResolvedCount, &a.PendingCount, &a.Operator, &submittedBy, &submittedAt,
		&confirmedBy, &confirmedAt, &created, &updated,
	); err != nil {
		return nil, err
	}
	if shelfID.Valid {
		sid := shelfID.Int64
		a.ShelfID = &sid
	}
	if submittedAt.Valid && submittedAt.String != "" {
		t := parseTS(submittedAt.String)
		a.SubmittedAt = &t
	}
	if confirmedAt.Valid && confirmedAt.String != "" {
		t := parseTS(confirmedAt.String)
		a.ConfirmedAt = &t
	}
	a.SubmittedBy = submittedBy.String
	a.ConfirmedBy = confirmedBy.String
	a.CreatedAt = parseTS(created)
	a.UpdatedAt = parseTS(updated)
	return a, nil
}

func createAuditOrder(ctx context.Context, db DBTX, a *AuditOrder) error {
	now := nowTS()
	res, err := db.ExecContext(ctx, `INSERT INTO audit_orders(
		code,scope,status,shelf_id,shelf_snapshot,parcel_count,matched_count,missing_count,extra_count,mismatch_count,resolved_count,pending_count,operator,submitted_by,submitted_at,confirmed_by,confirmed_at,created_at,updated_at)
		VALUES(?,?,?,NULLIF(?,0),?,?,?,?,?,0,0,0,?,'',NULL,'',NULL,?,?)`,
		a.Code, a.Scope, AuditDraft, nullableInt64(a.ShelfID), a.ShelfSnapshot, a.ParcelCount,
		a.MatchedCount, a.MissingCount, a.ExtraCount, a.Operator,
		now, now)
	if err != nil {
		return err
	}
	a.ID, _ = res.LastInsertId()
	a.Status = AuditDraft
	a.CreatedAt = parseTS(now)
	a.UpdatedAt = a.CreatedAt
	return nil
}

func nullableInt64(p *int64) any {
	if p == nil {
		return 0
	}
	return *p
}

func getAuditByID(ctx context.Context, db DBTX, id int64) (*AuditOrder, error) {
	return scanAudit(db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s FROM audit_orders WHERE id=?`, auditCols()), id))
}

func listAuditOrders(ctx context.Context, db DBTX, f auditFilter, page, pageSize int) ([]*AuditOrder, int64, error) {
	var (
		sb   strings.Builder
		args []any
	)
	sb.WriteString("1=1")
	if f.Status != "" {
		sb.WriteString(" AND status=?")
		args = append(args, f.Status)
	}
	if f.Scope != "" {
		sb.WriteString(" AND scope=?")
		args = append(args, f.Scope)
	}
	if f.ShelfID != 0 {
		sb.WriteString(" AND shelf_id=?")
		args = append(args, f.ShelfID)
	}
	cond := sb.String()

	var total int64
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM audit_orders WHERE %s`, cond), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := db.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM audit_orders WHERE %s ORDER BY id DESC LIMIT ? OFFSET ?`, auditCols(), cond), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*AuditOrder
	for rows.Next() {
		a, err := scanAudit(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}

// countOpenAllAudits 统计未结束的全货架盘点单数量
func countOpenAllAudits(ctx context.Context, db DBTX) (int64, error) {
	var n int64
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_orders WHERE shelf_id IS NULL AND status IN ('draft','submitted')`).Scan(&n)
	return n, err
}

// countOpenSingleAudits 统计未结束的单货架盘点单数量
func countOpenSingleAudits(ctx context.Context, db DBTX) (int64, error) {
	var n int64
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_orders WHERE shelf_id IS NOT NULL AND status IN ('draft','submitted')`).Scan(&n)
	return n, err
}

// setAuditSubmitted 设置已提交状态及差异计数
func setAuditSubmitted(ctx context.Context, db DBTX, id int64, matched, missing, extra, mismatch, pending int, status, submittedBy, now string) error {
	confirmedAt := "NULL"
	confirmedBy := "''"
	if status == AuditConfirmed {
		confirmedAt = "?"
		confirmedBy = "?"
	}
	q := fmt.Sprintf(`UPDATE audit_orders SET status=?,matched_count=?,missing_count=?,extra_count=?,mismatch_count=?,pending_count=?,resolved_count=0,submitted_by=?,submitted_at=?,confirmed_by=%s,confirmed_at=%s,updated_at=? WHERE id=?`,
		confirmedBy, confirmedAt)
	var args []any
	args = append(args, status, matched, missing, extra, mismatch, pending, submittedBy, now)
	if status == AuditConfirmed {
		args = append(args, submittedBy, now)
	}
	args = append(args, now, id)
	res, err := db.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	return nil
}

// setAuditConfirmed 将盘点单置为已确认
func setAuditConfirmed(ctx context.Context, db DBTX, id int64, operator, now string) error {
	res, err := db.ExecContext(ctx,
		`UPDATE audit_orders SET status=?,confirmed_by=?,confirmed_at=?,updated_at=? WHERE id=?`,
		AuditConfirmed, operator, now, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	return nil
}

// lockShelvesForAudit 为盘点单锁定快照包含的每个货架：向 audit_shelf_locks 插入
// (audit_id, shelf_id) 行。shelf_id 的 UNIQUE 约束确保同一货架同时只能被一张未结束
// 盘点单锁定（含 all 与覆盖该货架的 single 之间互斥），唯一冲突映射为 CodeConflict。
func lockShelvesForAudit(ctx context.Context, db DBTX, auditID int64, shelfIDs []int64) error {
	now := nowTS()
	for _, sid := range shelfIDs {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO audit_shelf_locks(audit_id,shelf_id,created_at) VALUES(?,?,?)`,
			auditID, sid, now); err != nil {
			if errIsUniqueViolation(err) {
				return errf(CodeConflict, "shelf %d already locked by an open audit", sid)
			}
			return err
		}
	}
	return nil
}

// unlockAuditShelves 释放盘点单持有的全部货架锁（盘点变 confirmed 时调用）。
func unlockAuditShelves(ctx context.Context, db DBTX, auditID int64) error {
	_, err := db.ExecContext(ctx, `DELETE FROM audit_shelf_locks WHERE audit_id=?`, auditID)
	return err
}

// recomputeAuditCounts 重新计算盘点单的 pending/resolved 差异计数
func recomputeAuditCounts(ctx context.Context, db DBTX, id int64) (pending, resolved int64, err error) {
	if err = db.QueryRowContext(ctx,
		`SELECT
			COALESCE(SUM(CASE WHEN status='pending' THEN 1 ELSE 0 END),0),
			COALESCE(SUM(CASE WHEN status='resolved' THEN 1 ELSE 0 END),0)
		 FROM discrepancy_records WHERE audit_id=?`, id).Scan(&pending, &resolved); err != nil {
		return 0, 0, err
	}
	_, err = db.ExecContext(ctx,
		`UPDATE audit_orders SET pending_count=?,resolved_count=?,updated_at=? WHERE id=?`,
		pending, resolved, nowTS(), id)
	return pending, resolved, err
}

// =============================================================================
// Audit items 盘点明细
// =============================================================================

func auditItemCols() string {
	return "id,audit_id,parcel_id,waybill_no,snapshot_shelf_id,snapshot_shelf_code,has_physical,actual_shelf_id,actual_shelf_code,discrepancy_type,created_at"
}

func scanAuditItem(s scanner) (*AuditItem, error) {
	it := &AuditItem{}
	var parcelID, snapshotShelfID, actualShelfID sql.NullInt64
	var hasPhysical int
	var created string
	if err := s.Scan(
		&it.ID, &it.AuditID, &parcelID, &it.WaybillNo, &snapshotShelfID, &it.SnapshotShelfCode,
		&hasPhysical, &actualShelfID, &it.ActualShelfCode, &it.DiscrepancyType, &created,
	); err != nil {
		return nil, err
	}
	if parcelID.Valid {
		pid := parcelID.Int64
		it.ParcelID = &pid
	}
	if snapshotShelfID.Valid {
		sid := snapshotShelfID.Int64
		it.SnapshotShelfID = &sid
	}
	if actualShelfID.Valid {
		aid := actualShelfID.Int64
		it.ActualShelfID = &aid
	}
	it.HasPhysical = hasPhysical != 0
	it.CreatedAt = parseTS(created)
	return it, nil
}

func insertAuditItem(ctx context.Context, db DBTX, it *AuditItem) error {
	now := nowTS()
	res, err := db.ExecContext(ctx, `INSERT INTO audit_items(
		audit_id,parcel_id,waybill_no,snapshot_shelf_id,snapshot_shelf_code,has_physical,actual_shelf_id,actual_shelf_code,discrepancy_type,created_at)
		VALUES(?,NULLIF(?,0),?,NULLIF(?,0),?,?,NULLIF(?,0),?,?,?)`,
		it.AuditID, nullableInt64(it.ParcelID), it.WaybillNo, nullableInt64(it.SnapshotShelfID), it.SnapshotShelfCode,
		boolToInt(it.HasPhysical), nullableInt64(it.ActualShelfID), it.ActualShelfCode, it.DiscrepancyType, now)
	if err != nil {
		return err
	}
	it.ID, _ = res.LastInsertId()
	it.CreatedAt = parseTS(now)
	return nil
}

func getAuditItemByWaybill(ctx context.Context, db DBTX, auditID int64, waybill string) (*AuditItem, error) {
	q := fmt.Sprintf(`SELECT %s FROM audit_items WHERE audit_id=? AND waybill_no=? LIMIT 1`, auditItemCols())
	return scanAuditItem(db.QueryRowContext(ctx, q, auditID, waybill))
}

// upsertActualFinding 登记实物：存在明细则更新实物信息，不存在则新建（实物有系统无）
func upsertActualFinding(ctx context.Context, db DBTX, auditID int64, waybill string, actualShelfID *int64, actualShelfCode string) error {
	now := nowTS()
	exist, err := getAuditItemByWaybill(ctx, db, auditID, waybill)
	if err != nil && !isNoRows(err) {
		return err
	}
	if exist != nil {
		_, err := db.ExecContext(ctx,
			`UPDATE audit_items SET has_physical=1,actual_shelf_id=NULLIF(?,0),actual_shelf_code=?,created_at=? WHERE id=?`,
			nullableInt64(actualShelfID), actualShelfCode, now, exist.ID)
		return err
	}
	it := &AuditItem{
		AuditID:         auditID,
		WaybillNo:       waybill,
		HasPhysical:     true,
		ActualShelfID:   actualShelfID,
		ActualShelfCode: actualShelfCode,
	}
	return insertAuditItem(ctx, db, it)
}

func updateAuditItemDiscrepancy(ctx context.Context, db DBTX, itemID int64, dtype string) error {
	_, err := db.ExecContext(ctx, `UPDATE audit_items SET discrepancy_type=? WHERE id=?`, dtype, itemID)
	return err
}

func listAuditItems(ctx context.Context, db DBTX, auditID int64, dtype string, page, pageSize int) ([]*AuditItem, int64, error) {
	cond := "audit_id=?"
	args := []any{auditID}
	if dtype != "" {
		if dtype == "match" {
			cond += " AND discrepancy_type=''"
		} else {
			cond += " AND discrepancy_type=?"
			args = append(args, dtype)
		}
	}
	var total int64
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM audit_items WHERE %s`, cond), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := db.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM audit_items WHERE %s ORDER BY id ASC LIMIT ? OFFSET ?`, auditItemCols(), cond), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*AuditItem
	for rows.Next() {
		it, err := scanAuditItem(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, it)
	}
	return out, total, rows.Err()
}

// listAuditItemsAll 提交盘点时全量加载明细（不分页）
func listAuditItemsAll(ctx context.Context, db DBTX, auditID int64) ([]*AuditItem, error) {
	rows, err := db.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM audit_items WHERE audit_id=? ORDER BY id ASC`, auditItemCols()), auditID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*AuditItem
	for rows.Next() {
		it, err := scanAuditItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// listAvailableParcelsAll 读取当前系统全部在架可用包裹（stored/stranded、未归档），
// 提交盘点时用于与实物登记核对：按运单号索引后比对系统当前货架。
func listAvailableParcelsAll(ctx context.Context, db DBTX) ([]*Parcel, error) {
	rows, err := db.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM parcels p WHERE p.archived=0 AND p.status IN ('stored','stranded') ORDER BY p.id ASC`, parcelCols()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Parcel
	for rows.Next() {
		p, err := scanParcel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// =============================================================================
// Discrepancy records 差异处理记录
// =============================================================================

func discCols() string {
	return "d.id,d.audit_id,d.audit_item_id,d.parcel_id,d.type,d.status,d.action,d.action_detail,d.operator,d.resolved_at,d.created_at,d.updated_at"
}

func scanDiscrepancy(s scanner) (*DiscrepancyRecord, error) {
	dr := &DiscrepancyRecord{}
	var parcelID sql.NullInt64
	var action, detail, operator, resolvedAt sql.NullString
	var created, updated string
	if err := s.Scan(
		&dr.ID, &dr.AuditID, &dr.AuditItemID, &parcelID, &dr.Type, &dr.Status,
		&action, &detail, &operator, &resolvedAt, &created, &updated,
	); err != nil {
		return nil, err
	}
	if parcelID.Valid {
		pid := parcelID.Int64
		dr.ParcelID = &pid
	}
	dr.Action = action.String
	dr.ActionDetail = detail.String
	dr.Operator = operator.String
	if resolvedAt.Valid && resolvedAt.String != "" {
		t := parseTS(resolvedAt.String)
		dr.ResolvedAt = &t
	}
	dr.CreatedAt = parseTS(created)
	dr.UpdatedAt = parseTS(updated)
	return dr, nil
}

func insertDiscrepancy(ctx context.Context, db DBTX, dr *DiscrepancyRecord) error {
	now := nowTS()
	res, err := db.ExecContext(ctx, `INSERT INTO discrepancy_records(
		audit_id,audit_item_id,parcel_id,type,status,action,action_detail,operator,resolved_at,created_at,updated_at)
		VALUES(?,?,NULLIF(?,0),?,?,'','','','',?,?)`,
		dr.AuditID, dr.AuditItemID, nullableInt64(dr.ParcelID), dr.Type, DiscPending, now, now)
	if err != nil {
		return err
	}
	dr.ID, _ = res.LastInsertId()
	dr.Status = DiscPending
	dr.CreatedAt = parseTS(now)
	dr.UpdatedAt = dr.CreatedAt
	return nil
}

func getDiscrepancyByID(ctx context.Context, db DBTX, id int64) (*DiscrepancyRecord, error) {
	q := fmt.Sprintf(`SELECT %s FROM discrepancy_records d WHERE d.id=?`, discCols())
	return scanDiscrepancy(db.QueryRowContext(ctx, q, id))
}

func listDiscrepancies(ctx context.Context, db DBTX, auditID int64, status string, page, pageSize int) ([]*DiscrepancyRecord, int64, error) {
	cond := "d.audit_id=?"
	args := []any{auditID}
	if status != "" {
		cond += " AND d.status=?"
		args = append(args, status)
	}
	var total int64
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM discrepancy_records d WHERE %s`, cond), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	// LEFT JOIN audit_items 一次取齐 waybill/shelf 展示字段，避免持有 rows 时逐行嵌套
	// getAuditItemByID：Store MaxOpenConns=1 下嵌套查询会等待 rows 释放连接而死锁。
	q := fmt.Sprintf(`SELECT %s,a.waybill_no,a.snapshot_shelf_code,a.actual_shelf_code
		FROM discrepancy_records d
		LEFT JOIN audit_items a ON a.id=d.audit_item_id
		WHERE %s ORDER BY d.id ASC LIMIT ? OFFSET ?`, discCols(), cond)
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*DiscrepancyRecord
	for rows.Next() {
		dr, err := scanDiscrepancyWithItem(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, dr)
	}
	return out, total, rows.Err()
}

// scanDiscrepancyWithItem 在 scanDiscrepancy 基础上额外读取 LEFT JOIN audit_items 的展示字段
// （waybill_no/snapshot_shelf_code/actual_shelf_code），一次扫描取齐，配合 listDiscrepancies
// 的单次 JOIN 查询，避免逐行嵌套查询。audit_item_id 为 0 或无关联时 JOIN 落空，字段为空，
// 与原先按需 getAuditItemByID 的行为一致。
func scanDiscrepancyWithItem(s scanner) (*DiscrepancyRecord, error) {
	dr := &DiscrepancyRecord{}
	var parcelID sql.NullInt64
	var action, detail, operator, resolvedAt sql.NullString
	var waybill, snapshotShelf, actualShelf sql.NullString
	var created, updated string
	if err := s.Scan(
		&dr.ID, &dr.AuditID, &dr.AuditItemID, &parcelID, &dr.Type, &dr.Status,
		&action, &detail, &operator, &resolvedAt, &created, &updated,
		&waybill, &snapshotShelf, &actualShelf,
	); err != nil {
		return nil, err
	}
	if parcelID.Valid {
		pid := parcelID.Int64
		dr.ParcelID = &pid
	}
	dr.Action = action.String
	dr.ActionDetail = detail.String
	dr.Operator = operator.String
	if resolvedAt.Valid && resolvedAt.String != "" {
		t := parseTS(resolvedAt.String)
		dr.ResolvedAt = &t
	}
	dr.CreatedAt = parseTS(created)
	dr.UpdatedAt = parseTS(updated)
	dr.WaybillNo = waybill.String
	dr.SnapshotShelfCode = snapshotShelf.String
	dr.ActualShelfCode = actualShelf.String
	return dr, nil
}

func getAuditItemByID(ctx context.Context, db DBTX, id int64) (*AuditItem, error) {
	q := fmt.Sprintf(`SELECT %s FROM audit_items WHERE id=?`, auditItemCols())
	return scanAuditItem(db.QueryRowContext(ctx, q, id))
}

// resolveDiscrepancy 标记差异已处理
func resolveDiscrepancy(ctx context.Context, db DBTX, id int64, action, detail, operator, now string) error {
	res, err := db.ExecContext(ctx,
		`UPDATE discrepancy_records SET status=?,action=?,action_detail=?,operator=?,resolved_at=?,updated_at=? WHERE id=? AND status=?`,
		DiscResolved, action, detail, operator, now, now, id, DiscPending)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errf(CodeBadTransition, "discrepancy not pending or already resolved")
	}
	return nil
}

// updateShelfUsedExact 将货架已用容量精确置为给定值（差异处理：correct_capacity）
func updateShelfUsedExact(ctx context.Context, db DBTX, id int64, used int) error {
	now := nowTS()
	res, err := db.ExecContext(ctx, `UPDATE shelves SET used=?,updated_at=? WHERE id=?`, used, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	return nil
}

// countShelfPhysicalParcels 统计指定盘点中某货架 has_physical=1 的去重实际包裹数
// （按运单号去重，用于 correct_capacity 校验与更正货架 used）。
func countShelfPhysicalParcels(ctx context.Context, db DBTX, auditID, shelfID int64) (int64, error) {
	var n int64
	err := db.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT waybill_no) FROM audit_items WHERE audit_id=? AND actual_shelf_id=? AND has_physical=1`,
		auditID, shelfID).Scan(&n)
	return n, err
}

// =============================================================================
// Inventory stats 盘点统计
// =============================================================================

func pendingDiscrepancyCountGlobal(ctx context.Context, db DBTX) (int64, error) {
	var n int64
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM discrepancy_records WHERE status='pending'`).Scan(&n)
	return n, err
}

func openAuditCount(ctx context.Context, db DBTX) (int64, error) {
	var n int64
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_orders WHERE status IN ('draft','submitted')`).Scan(&n)
	return n, err
}

// auditAccuracyStats 返回已提交/已确认盘点的匹配数与总明细数
func auditAccuracyStats(ctx context.Context, db DBTX) (matched, total int64, err error) {
	err = db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(matched_count),0), COALESCE(SUM(matched_count+missing_count+extra_count+mismatch_count),0)
		 FROM audit_orders WHERE status IN ('submitted','confirmed')`).Scan(&matched, &total)
	return matched, total, err
}

// completedAuditCount 统计已完成（confirmed）盘点单数量
func completedAuditCount(ctx context.Context, db DBTX) (int64, error) {
	var n int64
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_orders WHERE status='confirmed'`).Scan(&n)
	return n, err
}
