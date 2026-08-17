package app

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
)

// CreateAuditOrderRequest 创建盘点单请求
type CreateAuditOrderRequest struct {
	Scope   string `json:"scope"`              // single | all
	ShelfID int64  `json:"shelf_id,omitempty"` // scope=single 时必填
}

// shelfSnapshotEntry 盘点单货架占用快照条目
type shelfSnapshotEntry struct {
	ShelfID  int64  `json:"shelf_id"`
	Code     string `json:"code"`
	Used     int    `json:"used"`
	Capacity int    `json:"capacity"`
}

// CreateAuditOrder 创建盘点单：
//   - single：对指定 shelf_id 货架盘点；
//   - all：遍历全部未归档货架。
//
// 在事务内创建盘点单（draft）、保存各货架当前 used 快照，并把 stored/stranded 包裹
// 写入盘点明细快照。同范围已有未结束（draft/submitted）盘点时返回冲突；数据库唯一
// 约束冲突亦映射为冲突。
func (svc *Service) CreateAuditOrder(ctx context.Context, req *CreateAuditOrderRequest, operator string) (*AuditOrder, error) {
	scope := strings.TrimSpace(req.Scope)
	switch scope {
	case AuditScopeSingle, AuditScopeAll:
	default:
		return nil, errf(CodeInvalidParam, "scope must be single or all")
	}
	if scope == AuditScopeSingle && req.ShelfID <= 0 {
		return nil, errf(CodeInvalidParam, "shelf_id is required for single scope")
	}

	var result *AuditOrder
	err := svc.store.WithTx(ctx, func(tx DBTX) error {
		// 1. 选定目标货架
		var shelves []*Shelf
		switch scope {
		case AuditScopeSingle:
			sh, err := getShelfByID(ctx, tx, req.ShelfID)
			if err != nil {
				return wrapNotFound(err, "shelf")
			}
			shelves = []*Shelf{sh}
		case AuditScopeAll:
			list, err := listActiveShelves(ctx, tx)
			if err != nil {
				return err
			}
			shelves = list
		}

		// 2. 冲突检测：同范围已有未结束（draft/submitted）盘点
		if scope == AuditScopeSingle {
			open, err := shelfHasOpenAudit(ctx, tx, req.ShelfID)
			if err != nil {
				return err
			}
			if open {
				return errf(CodeConflict, "shelf %d already has an open audit", req.ShelfID)
			}
		} else {
			n, err := countOpenAllAudits(ctx, tx)
			if err != nil {
				return err
			}
			if n > 0 {
				return errf(CodeConflict, "an all-scope audit is already open")
			}
		}

		// 3. 生成盘点单编码
		code, err := uniqueAuditCode(ctx, tx)
		if err != nil {
			return err
		}

		// 4. 构建货架占用快照
		snapshot := make([]shelfSnapshotEntry, 0, len(shelves))
		for _, sh := range shelves {
			snapshot = append(snapshot, shelfSnapshotEntry{
				ShelfID: sh.ID, Code: sh.Code, Used: sh.Used, Capacity: sh.Capacity,
			})
		}
		snapJSON, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}

		// 5. 采集各货架在架包裹（stored/stranded）作为明细快照
		type shelfBucket struct {
			shelf   *Shelf
			parcels []*Parcel
		}
		buckets := make([]shelfBucket, 0, len(shelves))
		totalParcels := 0
		for _, sh := range shelves {
			parcels, err := listShelfParcelsForSnapshot(ctx, tx, sh.ID)
			if err != nil {
				return err
			}
			buckets = append(buckets, shelfBucket{shelf: sh, parcels: parcels})
			totalParcels += len(parcels)
		}

		// 6. 创建盘点单
		a := &AuditOrder{
			Code:          code,
			Scope:         scope,
			ShelfSnapshot: string(snapJSON),
			ParcelCount:   totalParcels,
			Operator:      operator,
		}
		if scope == AuditScopeSingle {
			sid := shelves[0].ID
			a.ShelfID = &sid
			a.ShelfCode = shelves[0].Code
		}
		if err := createAuditOrder(ctx, tx, a); err != nil {
			if errIsUniqueViolation(err) {
				return errf(CodeConflict, "audit already open for this scope")
			}
			return err
		}

		// 7. 锁定快照包含的每个货架（DB 级防并发：同一货架最多一张未结束盘点，
		//    含 all 与覆盖该货架的 single 之间互斥；唯一冲突映射 CodeConflict）
		shelfIDs := make([]int64, 0, len(shelves))
		for _, sh := range shelves {
			shelfIDs = append(shelfIDs, sh.ID)
		}
		if err := lockShelvesForAudit(ctx, tx, a.ID, shelfIDs); err != nil {
			return err
		}

		// 8. 写入盘点明细快照
		for _, b := range buckets {
			sid := b.shelf.ID
			for _, p := range b.parcels {
				item := &AuditItem{
					AuditID:           a.ID,
					ParcelID:          &p.ID,
					WaybillNo:         p.WaybillNo,
					SnapshotShelfID:   &sid,
					SnapshotShelfCode: b.shelf.Code,
				}
				if err := insertAuditItem(ctx, tx, item); err != nil {
					return err
				}
			}
		}

		// 9. 审计日志
		detail := fmt.Sprintf("code=%s scope=%s shelves=%d parcels=%d", a.Code, scope, len(shelves), totalParcels)
		if scope == AuditScopeSingle {
			detail = fmt.Sprintf("code=%s scope=single shelf=%s parcels=%d", a.Code, shelves[0].Code, totalParcels)
		}
		_ = logOperation(ctx, tx, "audit.create", "audit_order", a.ID, detail, operator)

		result = a
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// RegisterAuditActualRequest 登记盘点实际包裹请求
type RegisterAuditActualRequest struct {
	AuditID       int64  `json:"audit_id"`
	WaybillNo     string `json:"waybill_no"`
	ActualShelfID int64  `json:"actual_shelf_id"`
}

// RegisterAuditActual 在 draft 盘点单上登记实际发现的包裹：
//   - 盘点单必须处于 draft 状态（已 submitted/confirmed 不得修改）；
//   - actual_shelf_id 必须存在且属于本次盘点范围（single 仅限绑定货架，all 任意货架）；
//   - waybill_no 非空且长度合理（6-40 位字母数字与连字符）。
//
// 命中快照明细则更新实物信息，否则新建「实物有系统无」明细。返回登记后的明细。
func (svc *Service) RegisterAuditActual(ctx context.Context, req *RegisterAuditActualRequest, operator string) (*AuditItem, error) {
	// 1. 基础参数校验（开事务前 fail fast）
	if req.AuditID <= 0 {
		return nil, errf(CodeInvalidParam, "audit_id is required")
	}
	if req.ActualShelfID <= 0 {
		return nil, errf(CodeInvalidParam, "actual_shelf_id is required")
	}
	waybill := strings.TrimSpace(req.WaybillNo)
	if !waybillRe.MatchString(waybill) {
		return nil, errf(CodeInvalidParam, "waybill_no must be 6-40 alphanumeric chars")
	}

	var result *AuditItem
	err := svc.store.WithTx(ctx, func(tx DBTX) error {
		// 2. 加载盘点单，校验状态：仅 draft 可登记实物
		a, err := getAuditByID(ctx, tx, req.AuditID)
		if err != nil {
			return wrapNotFound(err, "audit")
		}
		if a.Status != AuditDraft {
			return errf(CodeBadTransition, "audit %s is %s, cannot register actual", a.Code, a.Status)
		}

		// 3. 校验货架存在且属于盘点范围
		sh, err := getShelfByID(ctx, tx, req.ActualShelfID)
		if err != nil {
			return wrapNotFound(err, "shelf")
		}
		inScope, err := shelfInAuditScope(a, sh.ID)
		if err != nil {
			return err
		}
		if !inScope {
			return errf(CodeInvalidParam, "shelf %s is not in audit scope", sh.Code)
		}

		// 4. 登记实物（命中快照则更新，否则新建实物有系统无明细）
		aid := sh.ID
		if err := upsertActualFinding(ctx, tx, a.ID, waybill, &aid, sh.Code); err != nil {
			return err
		}

		// 5. 读取登记后的明细返回
		item, err := getAuditItemByWaybill(ctx, tx, a.ID, waybill)
		if err != nil {
			return err
		}

		// 6. 审计日志
		detail := fmt.Sprintf("code=%s waybill=%s shelf=%s", a.Code, waybill, sh.Code)
		_ = logOperation(ctx, tx, "audit.actual", "audit_order", a.ID, detail, operator)

		result = item
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// SubmitAuditOrder 提交盘点单：在 draft 盘点单上识别并持久化差异。差异数为 0 时直接置为
// confirmed 并释放货架锁，否则置为 submitted 待差异确认。
//
// 仅 draft 可提交（已 submitted 不得重复提交、confirmed 不得修改）。事务内：
//  1. 全量加载本盘点 audit_items（系统快照 + 实物登记）；
//  2. 读取当前系统在架可用包裹（stored/stranded、未归档），按运单号索引；
//  3. 逐条识别差异：
//     - 快照中但未登记实物（has_physical=false）→ missing；
//     - 登记实物但系统无当前可用包裹 → extra；
//     - 系统当前货架与 actual_shelf 不同 → shelf_mismatch；
//     - 实物与系统一致 → match（discrepancy_type 留空）；
//  4. 为差异项更新 discrepancy_type 并写 discrepancy_records（pending）；
//  5. 更新盘点单差异统计与状态（差异数 0→confirmed 并释放锁，否则 submitted）；
//  6. 写 audit.submit 审计日志。
func (svc *Service) SubmitAuditOrder(ctx context.Context, auditID int64, operator string) (*AuditOrder, error) {
	if auditID <= 0 {
		return nil, errf(CodeInvalidParam, "audit_id is required")
	}

	var result *AuditOrder
	err := svc.store.WithTx(ctx, func(tx DBTX) error {
		// 1. 加载盘点单，校验状态：仅 draft 可提交
		a, err := getAuditByID(ctx, tx, auditID)
		if err != nil {
			return wrapNotFound(err, "audit")
		}
		if a.Status != AuditDraft {
			return errf(CodeBadTransition, "audit %s is %s, cannot submit", a.Code, a.Status)
		}

		// 2. 全量加载明细与当前系统在架可用包裹
		items, err := listAuditItemsAll(ctx, tx, a.ID)
		if err != nil {
			return err
		}
		current, err := listAvailableParcelsAll(ctx, tx)
		if err != nil {
			return err
		}
		parcelByWaybill := make(map[string]*Parcel, len(current))
		for _, p := range current {
			parcelByWaybill[p.WaybillNo] = p
		}

		// 3. 逐条识别差异并持久化
		var matched, missing, extra, mismatch int
		for _, it := range items {
			dtype := classifyAuditItem(it, parcelByWaybill)
			if dtype == "" {
				matched++
				continue
			}
			if err := updateAuditItemDiscrepancy(ctx, tx, it.ID, dtype); err != nil {
				return err
			}
			if err := insertDiscrepancy(ctx, tx, &DiscrepancyRecord{
				AuditID:     a.ID,
				AuditItemID: it.ID,
				ParcelID:    it.ParcelID,
				Type:        dtype,
			}); err != nil {
				return err
			}
			switch dtype {
			case DiscMissing:
				missing++
			case DiscExtra:
				extra++
			case DiscShelfMismatch:
				mismatch++
			}
		}

		// 4. 更新盘点单统计与状态：差异数为 0 时直接 confirmed 并释放货架锁，否则 submitted
		now := nowTS()
		pending := missing + extra + mismatch
		status := AuditSubmitted
		if pending == 0 {
			status = AuditConfirmed
		}
		if err := setAuditSubmitted(ctx, tx, a.ID, matched, missing, extra, mismatch, pending, status, operator, now); err != nil {
			return err
		}
		if status == AuditConfirmed {
			if err := unlockAuditShelves(ctx, tx, a.ID); err != nil {
				return err
			}
		}

		// 5. 回读最新盘点单作为返回值
		a, err = getAuditByID(ctx, tx, a.ID)
		if err != nil {
			return err
		}

		// 6. 审计日志
		detail := fmt.Sprintf("code=%s matched=%d missing=%d extra=%d mismatch=%d",
			a.Code, a.MatchedCount, a.MissingCount, a.ExtraCount, a.MismatchCount)
		_ = logOperation(ctx, tx, "audit.submit", "audit_order", a.ID, detail, operator)

		result = a
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ConfirmAuditDiscrepancyRequest 确认（处理）盘点差异请求
type ConfirmAuditDiscrepancyRequest struct {
	DiscrepancyID int64  `json:"discrepancy_id"`
	Action        string `json:"action"`                    // mark_exception | move | correct_capacity
	TargetShelfID int64  `json:"target_shelf_id,omitempty"` // action=move 必填目标货架；action=correct_capacity 可选，指定要修正的货架
	Reason        string `json:"reason,omitempty"`          // 处理说明/异常原因
}

// ConfirmAuditDiscrepancy 确认（处理）盘点差异：
//   - 仅 submitted 盘点单上的 pending 差异可处理（已 confirmed 不得再修改）；
//   - action=mark_exception / move：差异必须关联包裹且包裹未归档；
//   - action=mark_exception：包裹 stored→stranded（已 stranded 保留，幂等），写包裹状态历史；
//   - action=move：包裹须处于 stored/stranded，target_shelf_id>0，加载源/目标货架，目标启用
//     未归档且容量充足且不能与源相同；事务内调用 updateParcelShelf 与 incShelfUsed 原子更新
//     包裹位置、源 used-1、目标 used+1，并写 parcel.move 审计；
//   - action=correct_capacity：更正货架已用容量。确定要修正的货架为 target_shelf_id（可选），
//     否则差异明细 actual_shelf_id，否则 snapshot_shelf_id，且必须属于盘点范围；事务内统计该
//     盘点中该货架 has_physical=1 的去重实际包裹数，校验不超过 shelf.capacity 后将 shelves.used
//     精确更新为该数量，写 shelf.capacity.correct 审计；
//   - 调用 resolveDiscrepancy 记录 action/operator/处理时间，刷新盘点 pending 计数，
//     pending 归零则置盘点单为 confirmed 并释放货架锁；
//   - 写 audit.discrepancy.confirm 审计日志。
func (svc *Service) ConfirmAuditDiscrepancy(ctx context.Context, req *ConfirmAuditDiscrepancyRequest, operator string) (*AuditOrder, error) {
	if req.DiscrepancyID <= 0 {
		return nil, errf(CodeInvalidParam, "discrepancy_id is required")
	}
	action := strings.TrimSpace(req.Action)
	switch action {
	case ActionMarkException, ActionMove, ActionCorrectCapacity:
	default:
		return nil, errf(CodeInvalidParam, "unsupported action: %s", action)
	}
	if action == ActionMove && req.TargetShelfID <= 0 {
		return nil, errf(CodeInvalidParam, "target_shelf_id is required for move")
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "audit " + action
	}

	var result *AuditOrder
	err := svc.store.WithTx(ctx, func(tx DBTX) error {
		// 1. 加载差异记录，校验状态：仅 pending 可处理
		dr, err := getDiscrepancyByID(ctx, tx, req.DiscrepancyID)
		if err != nil {
			return wrapNotFound(err, "discrepancy")
		}
		if dr.Status != DiscPending {
			return errf(CodeBadTransition, "discrepancy %d is %s, cannot confirm", dr.ID, dr.Status)
		}

		// 2. 加载盘点单，校验状态：仅 submitted 可确认差异
		a, err := getAuditByID(ctx, tx, dr.AuditID)
		if err != nil {
			return wrapNotFound(err, "audit")
		}
		if a.Status != AuditSubmitted {
			return errf(CodeBadTransition, "audit %s is %s, cannot confirm discrepancy", a.Code, a.Status)
		}

		// 3. 按 action 校验/加载关联数据
		//    mark_exception / move 必须关联包裹且未归档；correct_capacity 按货架整体更正，无需关联包裹。
		var (
			p       *Parcel
			waybill string
		)
		if action != ActionCorrectCapacity {
			if dr.ParcelID == nil {
				return errf(CodeInvalidParam, "discrepancy %d has no associated parcel", dr.ID)
			}
			p, err = getParcelByID(ctx, tx, *dr.ParcelID)
			if err != nil {
				return wrapNotFound(err, "parcel")
			}
			if p.Archived {
				return errf(CodeNotFound, "parcel archived")
			}
			waybill = p.WaybillNo
		}

		// 4. 按 action 处理差异
		switch action {
		case ActionMarkException:
			// stored→stranded（已 stranded 保留，幂等），并写包裹状态历史
			switch p.Status {
			case StatusStored:
				if err := markParcelStranded(ctx, tx, p.ID); err != nil {
					return err
				}
				_ = logOperation(ctx, tx, "parcel.stranded", "parcel", p.ID,
					fmt.Sprintf("waybill=%s reason=audit:%s", p.WaybillNo, a.Code), operator)
				if err := addStatusHistory(ctx, tx, p.ID, p.Status, StatusStranded, reason, operator); err != nil {
					return err
				}
			case StatusStranded:
				// 已滞留，保留（幂等）
			default:
				return errf(CodeBadTransition, "parcel %s is %s, only stored/stranded can be marked exception", p.WaybillNo, p.Status)
			}
		case ActionMove:
			// 包裹须处于 stored/stranded
			if p.Status != StatusStored && p.Status != StatusStranded {
				return errf(CodeBadTransition, "parcel %s is %s, only stored/stranded can be moved", p.WaybillNo, p.Status)
			}
			if p.ShelfID == nil {
				return errf(CodeInvalidParam, "parcel %s has no source shelf", p.WaybillNo)
			}
			// 加载源货架与目标货架
			src, err := getShelfForUpdate(ctx, tx, *p.ShelfID)
			if err != nil {
				return wrapNotFound(err, "shelf")
			}
			dst, err := getShelfForUpdate(ctx, tx, req.TargetShelfID)
			if err != nil {
				return wrapNotFound(err, "target shelf")
			}
			if dst.ID == src.ID {
				return errf(CodeInvalidParam, "target shelf is the same as current")
			}
			if dst.Archived {
				return errf(CodeNotFound, "target shelf %s archived", dst.Code)
			}
			if !dst.Enabled {
				return errf(CodeShelfDisabled, "target shelf %s is disabled", dst.Code)
			}
			if dst.Used >= dst.Capacity {
				return errf(CodeShelfFull, "target shelf %s is full (%d/%d)", dst.Code, dst.Used, dst.Capacity)
			}
			// 原子更新包裹位置、源 used-1、目标 used+1
			if err := updateParcelShelf(ctx, tx, p.ID, req.TargetShelfID); err != nil {
				return err
			}
			if err := incShelfUsed(ctx, tx, src.ID, -1); err != nil {
				return err
			}
			if err := incShelfUsed(ctx, tx, dst.ID, 1); err != nil {
				return err
			}
			// 审计：parcel.move
			_ = logOperation(ctx, tx, "parcel.move", "parcel", p.ID,
				fmt.Sprintf("waybill=%s %s->%s", p.WaybillNo, src.Code, dst.Code), operator)
		case ActionCorrectCapacity:
			// 确定要修正的货架：target_shelf_id 优先，否则差异明细 actual_shelf_id，否则 snapshot_shelf_id
			it, err := getAuditItemByID(ctx, tx, dr.AuditItemID)
			if err != nil {
				return wrapNotFound(err, "audit item")
			}
			var shelfID int64
			switch {
			case req.TargetShelfID > 0:
				shelfID = req.TargetShelfID
			case it.ActualShelfID != nil:
				shelfID = *it.ActualShelfID
			case it.SnapshotShelfID != nil:
				shelfID = *it.SnapshotShelfID
			default:
				return errf(CodeInvalidParam, "cannot determine shelf to correct for discrepancy %d", dr.ID)
			}
			// 货架必须存在且属于盘点范围
			sh, err := getShelfForUpdate(ctx, tx, shelfID)
			if err != nil {
				return wrapNotFound(err, "shelf")
			}
			inScope, err := shelfInAuditScope(a, sh.ID)
			if err != nil {
				return err
			}
			if !inScope {
				return errf(CodeInvalidParam, "shelf %s is not in audit scope", sh.Code)
			}
			// 统计该盘点中该货架 has_physical=1 的去重实际包裹数
			count, err := countShelfPhysicalParcels(ctx, tx, a.ID, sh.ID)
			if err != nil {
				return err
			}
			if count > int64(sh.Capacity) {
				return errf(CodeShelfFull, "physical count %d exceeds shelf %s capacity %d", count, sh.Code, sh.Capacity)
			}
			// 精确更新货架已用容量
			if err := updateShelfUsedExact(ctx, tx, sh.ID, int(count)); err != nil {
				return err
			}
			// 审计：shelf.capacity.correct
			_ = logOperation(ctx, tx, "shelf.capacity.correct", "shelf", sh.ID,
				fmt.Sprintf("audit=%s shelf=%s used=%d->%d", a.Code, sh.Code, sh.Used, count), operator)
			waybill = it.WaybillNo
		}

		// 5. 记录差异处理动作/操作者/处理时间
		now := nowTS()
		if err := resolveDiscrepancy(ctx, tx, dr.ID, action, reason, operator, now); err != nil {
			return err
		}

		// 6. 刷新盘点 pending 计数，pending 归零则确认盘点单并释放货架锁
		pending, _, err := recomputeAuditCounts(ctx, tx, a.ID)
		if err != nil {
			return err
		}
		if pending == 0 {
			if err := setAuditConfirmed(ctx, tx, a.ID, operator, now); err != nil {
				return err
			}
			if err := unlockAuditShelves(ctx, tx, a.ID); err != nil {
				return err
			}
		}

		// 7. 回读最新盘点单作为返回值
		a, err = getAuditByID(ctx, tx, a.ID)
		if err != nil {
			return err
		}

		// 8. 审计日志
		detail := fmt.Sprintf("code=%s disc=%d action=%s waybill=%s", a.Code, dr.ID, action, waybill)
		_ = logOperation(ctx, tx, "audit.discrepancy.confirm", "audit_order", a.ID, detail, operator)

		result = a
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// =============================================================================
// Audit queries 盘点查询
// =============================================================================

// GetAuditOrder 按 id 获取盘点单详情。
func (svc *Service) GetAuditOrder(ctx context.Context, auditID int64) (*AuditOrder, error) {
	if auditID <= 0 {
		return nil, errf(CodeInvalidParam, "audit_id is required")
	}
	a, err := getAuditByID(ctx, svc.store.db, auditID)
	if err != nil {
		return nil, wrapNotFound(err, "audit")
	}
	return a, nil
}

// ListAuditOrders 分页查询盘点单，支持按状态/范围/货架筛选。
func (svc *Service) ListAuditOrders(ctx context.Context, f auditFilter, page, pageSize int) ([]*AuditOrder, int64, error) {
	if f.Status != "" && !validAuditStatus(f.Status) {
		return nil, 0, errf(CodeInvalidParam, "invalid status: %s", f.Status)
	}
	if f.Scope != "" && !validAuditScope(f.Scope) {
		return nil, 0, errf(CodeInvalidParam, "scope must be single or all")
	}
	if f.ShelfID < 0 {
		return nil, 0, errf(CodeInvalidParam, "invalid shelf_id: %d", f.ShelfID)
	}
	return listAuditOrders(ctx, svc.store.db, f, page, pageSize)
}

// ListAuditItems 分页查询指定盘点单的明细（含系统快照与实物登记）。
func (svc *Service) ListAuditItems(ctx context.Context, auditID int64, page, pageSize int) ([]*AuditItem, int64, error) {
	if auditID <= 0 {
		return nil, 0, errf(CodeInvalidParam, "audit_id is required")
	}
	return listAuditItems(ctx, svc.store.db, auditID, "", page, pageSize)
}

// ListAuditDiscrepancies 分页查询指定盘点单的差异记录，支持按差异状态（pending/resolved）筛选。
func (svc *Service) ListAuditDiscrepancies(ctx context.Context, auditID int64, status string, page, pageSize int) ([]*DiscrepancyRecord, int64, error) {
	if auditID <= 0 {
		return nil, 0, errf(CodeInvalidParam, "audit_id is required")
	}
	status = strings.TrimSpace(status)
	if status != "" && !validDiscStatus(status) {
		return nil, 0, errf(CodeInvalidParam, "invalid discrepancy status: %s", status)
	}
	return listDiscrepancies(ctx, svc.store.db, auditID, status, page, pageSize)
}

// =============================================================================
// Audit stats 盘点统计
// =============================================================================

// AuditStats 盘点模块统计概览
type AuditStats struct {
	CompletedOrders      int64   `json:"completed_orders"`      // 已完成（confirmed）盘点单数
	TotalItems           int64   `json:"total_items"`           // 已提交/已确认盘点的明细总数
	MatchedItems         int64   `json:"matched_items"`         // 一致明细数
	AccuracyRate         float64 `json:"accuracy_rate"`         // 准确率 matched/total（0-1），total 为 0 时记 0
	PendingDiscrepancies int64   `json:"pending_discrepancies"` // 全局待处理差异数
}

// AuditStats 返回盘点模块统计概览：
//   - completed_orders：已确认（confirmed）的盘点单数量；
//   - total_items / matched_items：已提交/已确认盘点单的明细总数与一致数；
//   - accuracy_rate：matched/total，total 为 0 时记为 0；
//   - pending_discrepancies：全局待处理差异数。
func (svc *Service) AuditStats(ctx context.Context) (*AuditStats, error) {
	s := &AuditStats{}

	completed, err := completedAuditCount(ctx, svc.store.db)
	if err != nil {
		return nil, err
	}
	s.CompletedOrders = completed

	matched, total, err := auditAccuracyStats(ctx, svc.store.db)
	if err != nil {
		return nil, err
	}
	s.MatchedItems = matched
	s.TotalItems = total
	if total > 0 {
		s.AccuracyRate = float64(matched) / float64(total)
	}

	pending, err := pendingDiscrepancyCountGlobal(ctx, svc.store.db)
	if err != nil {
		return nil, err
	}
	s.PendingDiscrepancies = pending
	return s, nil
}

// =============================================================================
// helpers
// =============================================================================

// listActiveShelves 列出全部未归档货架（不分页），用于全货架盘点快照
func listActiveShelves(ctx context.Context, db DBTX) ([]*Shelf, error) {
	rows, err := db.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM shelves WHERE archived=0 ORDER BY id ASC`, shelfCols()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Shelf
	for rows.Next() {
		sh, err := scanShelf(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

// shelfHasOpenAudit 判断指定货架是否已有未结束（draft/submitted）的单货架盘点单
func shelfHasOpenAudit(ctx context.Context, db DBTX, shelfID int64) (bool, error) {
	var n int64
	err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM audit_orders WHERE shelf_id=? AND status IN ('draft','submitted')`, shelfID).Scan(&n)
	return n > 0, err
}

// shelfInAuditScope 判断货架是否属于盘点单创建时的范围快照。
func shelfInAuditScope(a *AuditOrder, shelfID int64) (bool, error) {
	if a.Scope == AuditScopeSingle {
		return a.ShelfID != nil && *a.ShelfID == shelfID, nil
	}
	if a.Scope != AuditScopeAll {
		return false, fmt.Errorf("invalid audit scope %q", a.Scope)
	}
	shelfIDs, err := parseShelfSnapshotIDs(a.ShelfSnapshot)
	if err != nil {
		return false, fmt.Errorf("decode shelf snapshot for audit %d: %w", a.ID, err)
	}
	for _, id := range shelfIDs {
		if id == shelfID {
			return true, nil
		}
	}
	return false, nil
}

func parseShelfSnapshotIDs(snapshot string) ([]int64, error) {
	var entries []shelfSnapshotEntry
	if err := json.Unmarshal([]byte(snapshot), &entries); err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(entries))
	seen := make(map[int64]struct{}, len(entries))
	for _, entry := range entries {
		if entry.ShelfID <= 0 {
			return nil, fmt.Errorf("invalid shelf_id %d", entry.ShelfID)
		}
		if _, ok := seen[entry.ShelfID]; ok {
			continue
		}
		seen[entry.ShelfID] = struct{}{}
		ids = append(ids, entry.ShelfID)
	}
	return ids, nil
}

// listShelfParcelsForSnapshot 列出指定货架上处于在架状态（stored/stranded）的未归档包裹，用于盘点明细快照
func listShelfParcelsForSnapshot(ctx context.Context, db DBTX, shelfID int64) ([]*Parcel, error) {
	rows, err := db.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM parcels p WHERE p.shelf_id=? AND p.archived=0 AND p.status IN ('stored','stranded') ORDER BY p.id ASC`, parcelCols()),
		shelfID)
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

// generateAuditCode 生成盘点单编码：AUD<YYYYMMDD><5位随机>
func generateAuditCode() (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	n := binary.BigEndian.Uint32(b[:]) % 100000
	date := strings.ReplaceAll(strings.SplitN(nowTS(), " ", 2)[0], "-", "")
	return fmt.Sprintf("AUD%s%05d", date, n), nil
}

// uniqueAuditCode 生成不与现存盘点单重复的编码（最多重试 8 次）
func uniqueAuditCode(ctx context.Context, db DBTX) (string, error) {
	for i := 0; i < 8; i++ {
		code, err := generateAuditCode()
		if err != nil {
			return "", err
		}
		var exists int64
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_orders WHERE code=?`, code).Scan(&exists); err != nil {
			return "", err
		}
		if exists == 0 {
			return code, nil
		}
	}
	return generateAuditCode()
}

// classifyAuditItem 按 waybill/快照/actual_shelf 识别单条盘点明细的差异类型：
//   - 快照中但未登记实物（!has_physical）→ missing（系统有实物无）；
//   - 登记实物但系统无当前可用包裹 → extra（实物有系统无）；
//   - 系统当前货架与 actual_shelf 不同 → shelf_mismatch（货架位置不一致）；
//   - 实物与系统一致 → ""（match，无差异）。
func classifyAuditItem(it *AuditItem, parcelByWaybill map[string]*Parcel) string {
	if !it.HasPhysical {
		return DiscMissing
	}
	p, ok := parcelByWaybill[it.WaybillNo]
	if !ok {
		return DiscExtra
	}
	if int64Val(p.ShelfID) != int64Val(it.ActualShelfID) {
		return DiscShelfMismatch
	}
	return ""
}

// int64Val 解引用 *int64，nil 视为 0（用于货架 id 比对）。
func int64Val(p *int64) int64 {
	if p != nil {
		return *p
	}
	return 0
}

// validAuditStatus 判断是否为合法盘点单状态
func validAuditStatus(s string) bool {
	switch s {
	case AuditDraft, AuditSubmitted, AuditConfirmed:
		return true
	}
	return false
}

// validAuditScope 判断是否为合法盘点范围
func validAuditScope(s string) bool {
	switch s {
	case AuditScopeSingle, AuditScopeAll:
		return true
	}
	return false
}

// validDiscStatus 判断是否为合法差异状态
func validDiscStatus(s string) bool {
	switch s {
	case DiscPending, DiscResolved:
		return true
	}
	return false
}
