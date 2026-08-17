package app

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	phoneRe   = regexp.MustCompile(`^1[3-9]\d{9}$`)
	waybillRe = regexp.MustCompile(`^[A-Za-z0-9\-]{6,40}$`)
	dateRe    = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// Service 业务逻辑层
type Service struct {
	store *Store
}

func NewService(s *Store) *Service { return &Service{store: s} }

// ---- Residents ----

func (svc *Service) CreateResident(ctx context.Context, r *Resident, operator string) (*Resident, error) {
	if err := validateResident(r); err != nil {
		return nil, err
	}
	if err := createResident(ctx, svc.store.db, r); err != nil {
		return nil, err
	}
	_ = logOperation(ctx, svc.store.db, "resident.create", "resident", r.ID, fmt.Sprintf("name=%s phone=%s", r.Name, maskPhone(r.Phone)), operator)
	return r, nil
}

func (svc *Service) GetResident(ctx context.Context, id int64) (*Resident, error) {
	r, err := getResidentByID(ctx, svc.store.db, id)
	if err != nil {
		return nil, wrapNotFound(err, "resident")
	}
	return r, nil
}

func (svc *Service) UpdateResident(ctx context.Context, r *Resident, operator string) (*Resident, error) {
	if err := validateResident(r); err != nil {
		return nil, err
	}
	if err := updateResident(ctx, svc.store.db, r); err != nil {
		return nil, wrapNotFound(err, "resident")
	}
	_ = logOperation(ctx, svc.store.db, "resident.update", "resident", r.ID, "", operator)
	return r, nil
}

func (svc *Service) ArchiveResident(ctx context.Context, id int64, operator string) error {
	if err := archiveResident(ctx, svc.store.db, id); err != nil {
		return wrapNotFound(err, "resident")
	}
	_ = logOperation(ctx, svc.store.db, "resident.archive", "resident", id, "", operator)
	return nil
}

func (svc *Service) ListResidents(ctx context.Context, page, pageSize int) ([]*Resident, int64, error) {
	return listResidents(ctx, svc.store.db, page, pageSize)
}

// ---- Couriers ----

func (svc *Service) CreateCourier(ctx context.Context, c *CourierCompany, operator string) (*CourierCompany, error) {
	if err := validateCourier(c); err != nil {
		return nil, err
	}
	if err := createCourier(ctx, svc.store.db, c); err != nil {
		if errIsUniqueViolation(err) {
			return nil, errf(CodeConflict, "courier code already exists: %s", c.Code)
		}
		return nil, err
	}
	_ = logOperation(ctx, svc.store.db, "courier.create", "courier", c.ID, c.Name, operator)
	return c, nil
}

func (svc *Service) GetCourier(ctx context.Context, id int64) (*CourierCompany, error) {
	c, err := getCourierByID(ctx, svc.store.db, id)
	if err != nil {
		return nil, wrapNotFound(err, "courier")
	}
	return c, nil
}

func (svc *Service) UpdateCourier(ctx context.Context, c *CourierCompany, operator string) (*CourierCompany, error) {
	if err := validateCourier(c); err != nil {
		return nil, err
	}
	if err := updateCourier(ctx, svc.store.db, c); err != nil {
		if errIsUniqueViolation(err) {
			return nil, errf(CodeConflict, "courier code already exists: %s", c.Code)
		}
		return nil, wrapNotFound(err, "courier")
	}
	_ = logOperation(ctx, svc.store.db, "courier.update", "courier", c.ID, "", operator)
	return c, nil
}

func (svc *Service) ArchiveCourier(ctx context.Context, id int64, operator string) error {
	if err := archiveCourier(ctx, svc.store.db, id); err != nil {
		return wrapNotFound(err, "courier")
	}
	_ = logOperation(ctx, svc.store.db, "courier.archive", "courier", id, "", operator)
	return nil
}

func (svc *Service) ListCouriers(ctx context.Context, page, pageSize int, includeArchived bool) ([]*CourierCompany, int64, error) {
	return listCouriers(ctx, svc.store.db, page, pageSize, includeArchived)
}

// ---- Shelves ----

func (svc *Service) CreateShelf(ctx context.Context, sh *Shelf, operator string) (*Shelf, error) {
	if err := validateShelf(sh); err != nil {
		return nil, err
	}
	if err := createShelf(ctx, svc.store.db, sh); err != nil {
		if errIsUniqueViolation(err) {
			return nil, errf(CodeConflict, "shelf code already exists: %s", sh.Code)
		}
		return nil, err
	}
	_ = logOperation(ctx, svc.store.db, "shelf.create", "shelf", sh.ID, fmt.Sprintf("code=%s cap=%d", sh.Code, sh.Capacity), operator)
	return sh, nil
}

func (svc *Service) GetShelf(ctx context.Context, id int64) (*Shelf, error) {
	sh, err := getShelfByID(ctx, svc.store.db, id)
	if err != nil {
		return nil, wrapNotFound(err, "shelf")
	}
	return sh, nil
}

func (svc *Service) UpdateShelf(ctx context.Context, sh *Shelf, operator string) (*Shelf, error) {
	if err := validateShelf(sh); err != nil {
		return nil, err
	}
	if err := updateShelf(ctx, svc.store.db, sh); err != nil {
		if errIsUniqueViolation(err) {
			return nil, errf(CodeConflict, "shelf code already exists: %s", sh.Code)
		}
		return nil, wrapNotFound(err, "shelf")
	}
	_ = logOperation(ctx, svc.store.db, "shelf.update", "shelf", sh.ID, "", operator)
	return sh, nil
}

func (svc *Service) ArchiveShelf(ctx context.Context, id int64, operator string) error {
	if err := archiveShelf(ctx, svc.store.db, id); err != nil {
		// 区分：不存在 vs 仍有占用
		if _, gerr := getShelfByID(ctx, svc.store.db, id); gerr != nil {
			return wrapNotFound(gerr, "shelf")
		}
		sh, _ := getShelfByID(ctx, svc.store.db, id)
		if sh != nil && sh.Used > 0 {
			return errf(CodeConflict, "shelf %s still has %d occupied parcels", sh.Code, sh.Used)
		}
		return wrapNotFound(err, "shelf")
	}
	_ = logOperation(ctx, svc.store.db, "shelf.archive", "shelf", id, "", operator)
	return nil
}

func (svc *Service) ListShelves(ctx context.Context, page, pageSize int) ([]*Shelf, int64, error) {
	return listShelves(ctx, svc.store.db, page, pageSize)
}

// ---- Parcels: storage (入库) ----

// StoreParcel 入库：校验运单号唯一、收件人/手机号格式、货架启用，生成6位取件码，占用货架容量（事务）
func (svc *Service) StoreParcel(ctx context.Context, p *Parcel, operator string) (*Parcel, error) {
	if err := validateParcelStore(p); err != nil {
		return nil, err
	}

	var result *Parcel
	err := svc.store.WithTx(ctx, func(tx DBTX) error {
		// 1. 校验运单号唯一
		exist, err := getParcelByWaybill(ctx, tx, p.WaybillNo)
		if err != nil && !isNoRows(err) {
			return err
		}
		if exist != nil {
			return errf(CodeConflict, "waybill_no already stored: %s", p.WaybillNo)
		}
		// 2. 校验货架
		sh, err := getShelfForUpdate(ctx, tx, p.shelfIDVal())
		if err != nil {
			return wrapNotFound(err, "shelf")
		}
		if sh.Archived {
			return errf(CodeNotFound, "shelf %s archived", sh.Code)
		}
		if !sh.Enabled {
			return errf(CodeShelfDisabled, "shelf %s is disabled", sh.Code)
		}
		if sh.Used >= sh.Capacity {
			return errf(CodeShelfFull, "shelf %s is full (%d/%d)", sh.Code, sh.Used, sh.Capacity)
		}
		// 3. 生成取件码（与现存待取件包裹取件码尽量不重复）
		code, err := uniquePickupCode(ctx, tx)
		if err != nil {
			return err
		}
		// 4. 写入包裹
		now := nowTS()
		p.PickupCode = code
		p.Status = StatusStored
		p.StoredAt = parseTS(now)
		if err := insertParcel(ctx, tx, p); err != nil {
			if errIsUniqueViolation(err) {
				return errf(CodeConflict, "waybill_no already stored: %s", p.WaybillNo)
			}
			return err
		}
		// 5. 占用货架容量
		if err := incShelfUsed(ctx, tx, sh.ID, 1); err != nil {
			return err
		}
		// 6. 审计 + 状态历史
		_ = logOperation(ctx, tx, "parcel.store", "parcel", p.ID, fmt.Sprintf("waybill=%s shelf=%s code=%s", p.WaybillNo, sh.Code, code), operator)
		_ = addStatusHistory(ctx, tx, p.ID, "", StatusStored, "inbound", operator)
		// 7. 自动生成首次通知任务（模板缺失或当日已存在时静默跳过，不影响入库）
		svc.createFirstNotifyTask(ctx, tx, p, operator)
		result = p
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (svc *Service) GetParcel(ctx context.Context, id int64) (*Parcel, error) {
	p, err := getParcelByID(ctx, svc.store.db, id)
	if err != nil {
		return nil, wrapNotFound(err, "parcel")
	}
	return p, nil
}

func (svc *Service) UpdateParcel(ctx context.Context, p *Parcel, operator string) (*Parcel, error) {
	if err := validateRecipient(p.RecipientName, p.RecipientPhone); err != nil {
		return nil, err
	}
	if err := updateParcelMeta(ctx, svc.store.db, p); err != nil {
		return nil, wrapNotFound(err, "parcel")
	}
	_ = logOperation(ctx, svc.store.db, "parcel.update", "parcel", p.ID, "", operator)
	return p, nil
}

func (svc *Service) ArchiveParcel(ctx context.Context, id int64, operator string) error {
	if err := archiveParcel(ctx, svc.store.db, id); err != nil {
		return wrapNotFound(err, "parcel")
	}
	_ = logOperation(ctx, svc.store.db, "parcel.archive", "parcel", id, "", operator)
	return nil
}

func (svc *Service) ListParcels(ctx context.Context, f parcelFilter, page, pageSize int) ([]*Parcel, int64, error) {
	if f.StoredDate != "" && !dateRe.MatchString(f.StoredDate) {
		return nil, 0, errf(CodeInvalidParam, "stored_date must be YYYY-MM-DD")
	}
	if f.Status != "" && !validStatus(f.Status) {
		return nil, 0, errf(CodeInvalidParam, "invalid status: %s", f.Status)
	}
	return listParcels(ctx, svc.store.db, f, page, pageSize)
}

// ---- Parcels: pickup (核销取件) ----

// Pickup 核销取件：校验取件码与包裹状态，记录取件时间/终端/操作人，释放货架容量（事务）
func (svc *Service) Pickup(ctx context.Context, code, terminal, operator string) (*PickupRecord, error) {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return nil, errf(CodePickupInvalid, "pickup code must be 6 digits")
	}
	var rec *PickupRecord
	err := svc.store.WithTx(ctx, func(tx DBTX) error {
		p, err := getParcelByPickupCode(ctx, tx, code)
		if err != nil {
			if isNoRows(err) {
				return errf(CodePickupInvalid, "pickup code not found")
			}
			return err
		}
		if p.Status == StatusPicked {
			return errf(CodeAlreadyPicked, "parcel %s already picked", p.WaybillNo)
		}
		if p.Status == StatusReturned {
			return errf(CodeBadTransition, "parcel %s already returned", p.WaybillNo)
		}
		if p.Archived {
			return errf(CodeNotFound, "parcel archived")
		}
		now := nowTS()
		if err := pickupParcel(ctx, tx, p.ID, now, terminal, operator); err != nil {
			return err
		}
		// 释放货架容量
		if p.ShelfID != nil {
			if err := incShelfUsed(ctx, tx, *p.ShelfID, -1); err != nil {
				return err
			}
		}
		// 取件记录（长期保留）
		rec = &PickupRecord{
			ParcelID:   p.ID,
			WaybillNo:  p.WaybillNo,
			PickupCode: code,
			PickupTime: parseTS(now),
			Terminal:   terminal,
			Operator:   operator,
		}
		if err := insertPickupRecord(ctx, tx, rec); err != nil {
			return err
		}
		_ = logOperation(ctx, tx, "parcel.pickup", "parcel", p.ID, fmt.Sprintf("waybill=%s terminal=%s", p.WaybillNo, terminal), operator)
		_ = addStatusHistory(ctx, tx, p.ID, p.Status, StatusPicked, "picked up", operator)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rec, nil
}

func (svc *Service) ListPickupRecords(ctx context.Context, parcelID int64, page, pageSize int) ([]*PickupRecord, int64, error) {
	return listPickupRecords(ctx, svc.store.db, parcelID, page, pageSize)
}

// runParcelTx 取出包裹（校验未归档），在事务内执行 op，并返回最新包裹。
func (svc *Service) runParcelTx(ctx context.Context, id int64, op func(tx DBTX, p *Parcel) error) (*Parcel, error) {
	var result *Parcel
	err := svc.store.WithTx(ctx, func(tx DBTX) error {
		p, err := getParcelByID(ctx, tx, id)
		if err != nil {
			return wrapNotFound(err, "parcel")
		}
		if p.Archived {
			return errf(CodeNotFound, "parcel archived")
		}
		if err := op(tx, p); err != nil {
			return err
		}
		if updated, err := getParcelByID(ctx, tx, id); err == nil {
			result = updated
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// MoveParcel 移架：校验目标货架启用且容量充足，事务内调整容量
func (svc *Service) MoveParcel(ctx context.Context, id, targetShelfID int64, operator string) (*Parcel, error) {
	return svc.runParcelTx(ctx, id, func(tx DBTX, p *Parcel) error {
		if p.Status == StatusPicked {
			return errf(CodeBadTransition, "cannot move a picked parcel")
		}
		if p.Status == StatusReturned {
			return errf(CodeBadTransition, "cannot move a returned parcel")
		}
		if p.ShelfID != nil && *p.ShelfID == targetShelfID {
			return errf(CodeInvalidParam, "target shelf is the same as current")
		}
		src, err := getShelfForUpdate(ctx, tx, *p.ShelfID)
		if err != nil {
			return wrapNotFound(err, "shelf")
		}
		dst, err := getShelfForUpdate(ctx, tx, targetShelfID)
		if err != nil {
			return wrapNotFound(err, "target shelf")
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
		if err := moveParcelShelf(ctx, tx, p.ID, targetShelfID); err != nil {
			return err
		}
		if err := incShelfUsed(ctx, tx, src.ID, -1); err != nil {
			return err
		}
		if err := incShelfUsed(ctx, tx, dst.ID, 1); err != nil {
			return err
		}
		return logOperation(ctx, tx, "parcel.move", "parcel", p.ID, fmt.Sprintf("waybill=%s %s->%s", p.WaybillNo, src.Code, dst.Code), operator)
	})
}

// ReturnParcel 退回快递公司：必须填写原因，释放货架容量
func (svc *Service) ReturnParcel(ctx context.Context, id int64, reason, operator string) (*Parcel, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, errf(CodeInvalidParam, "return reason is required")
	}
	return svc.runParcelTx(ctx, id, func(tx DBTX, p *Parcel) error {
		if p.Status == StatusPicked {
			return errf(CodeBadTransition, "cannot return a picked parcel")
		}
		if p.Status == StatusReturned {
			return errf(CodeBadTransition, "parcel already returned")
		}
		if err := returnParcel(ctx, tx, p.ID, reason); err != nil {
			return err
		}
		if p.ShelfID != nil {
			if err := incShelfUsed(ctx, tx, *p.ShelfID, -1); err != nil {
				return err
			}
		}
		_ = logOperation(ctx, tx, "parcel.return", "parcel", p.ID, fmt.Sprintf("waybill=%s reason=%s", p.WaybillNo, reason), operator)
		return addStatusHistory(ctx, tx, p.ID, p.Status, StatusReturned, reason, operator)
	})
}

// MarkStranded 标记滞留：仅 stored 状态可标记
func (svc *Service) MarkStranded(ctx context.Context, id int64, reason, operator string) (*Parcel, error) {
	if reason == "" {
		reason = "overdue"
	}
	return svc.runParcelTx(ctx, id, func(tx DBTX, p *Parcel) error {
		if p.Status != StatusStored {
			return errf(CodeBadTransition, "only stored parcels can be marked stranded")
		}
		if err := markParcelStranded(ctx, tx, p.ID); err != nil {
			return err
		}
		_ = logOperation(ctx, tx, "parcel.stranded", "parcel", p.ID, fmt.Sprintf("waybill=%s reason=%s", p.WaybillNo, reason), operator)
		return addStatusHistory(ctx, tx, p.ID, p.Status, StatusStranded, reason, operator)
	})
}

// ---- Logs ----

func (svc *Service) ListLogs(ctx context.Context, targetType string, targetID int64, page, pageSize int) ([]*OperationLog, int64, error) {
	return listLogs(ctx, svc.store.db, targetType, targetID, page, pageSize)
}

// =============================================================================
// Notifications
// =============================================================================

// ---- Notify templates ----

func (svc *Service) CreateNotifyTemplate(ctx context.Context, t *NotifyTemplate, operator string) (*NotifyTemplate, error) {
	if err := validateNotifyTemplate(t); err != nil {
		return nil, err
	}
	if err := createNotifyTemplate(ctx, svc.store.db, t); err != nil {
		if errIsUniqueViolation(err) {
			return nil, errf(CodeConflict, "template code already exists: %s", t.Code)
		}
		return nil, err
	}
	_ = logOperation(ctx, svc.store.db, "notify_template.create", "notify_template", t.ID, fmt.Sprintf("code=%s type=%s", t.Code, t.Type), operator)
	return t, nil
}

func (svc *Service) GetNotifyTemplate(ctx context.Context, id int64) (*NotifyTemplate, error) {
	t, err := getNotifyTemplateByID(ctx, svc.store.db, id)
	if err != nil {
		return nil, wrapNotFound(err, "notify_template")
	}
	return t, nil
}

func (svc *Service) UpdateNotifyTemplate(ctx context.Context, t *NotifyTemplate, operator string) (*NotifyTemplate, error) {
	if err := validateNotifyTemplate(t); err != nil {
		return nil, err
	}
	if err := updateNotifyTemplate(ctx, svc.store.db, t); err != nil {
		if errIsUniqueViolation(err) {
			return nil, errf(CodeConflict, "template code already exists: %s", t.Code)
		}
		return nil, wrapNotFound(err, "notify_template")
	}
	_ = logOperation(ctx, svc.store.db, "notify_template.update", "notify_template", t.ID, "", operator)
	return t, nil
}

func (svc *Service) ArchiveNotifyTemplate(ctx context.Context, id int64, operator string) error {
	if err := archiveNotifyTemplate(ctx, svc.store.db, id); err != nil {
		return wrapNotFound(err, "notify_template")
	}
	_ = logOperation(ctx, svc.store.db, "notify_template.archive", "notify_template", id, "", operator)
	return nil
}

func (svc *Service) ListNotifyTemplates(ctx context.Context, typ string, page, pageSize int) ([]*NotifyTemplate, int64, error) {
	if typ != "" && !validNotifyType(typ) {
		return nil, 0, errf(CodeInvalidParam, "invalid type: %s", typ)
	}
	return listNotifyTemplates(ctx, svc.store.db, typ, page, pageSize)
}

// ---- Notify tasks: 分页查询（脱敏手机号）----

func (svc *Service) ListNotifyTasks(ctx context.Context, f notifyTaskFilter, page, pageSize int) ([]*NotifyTask, int64, error) {
	if f.Type != "" && !validNotifyType(f.Type) {
		return nil, 0, errf(CodeInvalidParam, "invalid type: %s", f.Type)
	}
	if f.Status != "" && !validNotifyStatus(f.Status) {
		return nil, 0, errf(CodeInvalidParam, "invalid status: %s", f.Status)
	}
	if f.NotifyDate != "" && !dateRe.MatchString(f.NotifyDate) {
		return nil, 0, errf(CodeInvalidParam, "notify_date must be YYYY-MM-DD")
	}
	list, total, err := listNotifyTasks(ctx, svc.store.db, f, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	// 普通查询脱敏手机号
	for _, t := range list {
		t.RecipientPhone = maskPhone(t.RecipientPhone)
	}
	return list, total, nil
}

// ---- Notify tasks: 手动补发 ----

// ResendNotifyTask 手动补发：校验包裹仍处于待取或滞留状态，将任务重置为待发送并写审计
func (svc *Service) ResendNotifyTask(ctx context.Context, taskID int64, operator string) (*NotifyTask, error) {
	var result *NotifyTask
	err := svc.store.WithTx(ctx, func(tx DBTX) error {
		t, err := getNotifyTaskByID(ctx, tx, taskID)
		if err != nil {
			return wrapNotFound(err, "notify_task")
		}
		p, err := getParcelByID(ctx, tx, t.ParcelID)
		if err != nil {
			return wrapNotFound(err, "parcel")
		}
		// 已取件和已退回包裹不得继续通知
		if !canNotifyStatus(p.Status) {
			return errf(CodeBadTransition, "parcel %s status %s cannot be notified", p.WaybillNo, p.Status)
		}
		if err := resendNotifyTask(ctx, tx, taskID); err != nil {
			return err
		}
		_ = logOperation(ctx, tx, "notify.resend", "notify_task", taskID,
			fmt.Sprintf("parcel=%s waybill=%s type=%s", strconv.FormatInt(p.ID, 10), p.WaybillNo, t.Type), operator)
		updated, err := getNotifyTaskByID(ctx, tx, taskID)
		if err == nil {
			result = updated
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ---- Notify tasks: 发送结果登记 ----

// RegisterNotifyResult 登记发送结果：success/failed，失败需记录原因，失败时 retry_count+1，并写入发送记录与审计
func (svc *Service) RegisterNotifyResult(ctx context.Context, taskID int64, status, reason, operator string) (*NotifyTask, error) {
	status = strings.TrimSpace(status)
	if !validNotifyStatus(status) || status == NotifyStatusPending {
		return nil, errf(CodeInvalidParam, "status must be success or failed")
	}
	if status == NotifyStatusFailed && strings.TrimSpace(reason) == "" {
		return nil, errf(CodeInvalidParam, "reason is required when failed")
	}
	var result *NotifyTask
	err := svc.store.WithTx(ctx, func(tx DBTX) error {
		t, err := getNotifyTaskByID(ctx, tx, taskID)
		if err != nil {
			return wrapNotFound(err, "notify_task")
		}
		if err := updateNotifyTaskResult(ctx, tx, taskID, status, reason); err != nil {
			return err
		}
		// 发送记录：attempt = 已有记录数+1
		count, err := countNotifySendRecords(ctx, tx, taskID)
		if err != nil {
			return err
		}
		now := parseTS(nowTS())
		rec := &NotifySendRecord{
			TaskID: taskID, ParcelID: t.ParcelID, Channel: t.Channel, Phone: t.RecipientPhone,
			Status: status, Reason: reason, Attempt: count + 1, SentAt: &now,
		}
		if err := insertNotifySendRecord(ctx, tx, rec); err != nil {
			return err
		}
		_ = logOperation(ctx, tx, "notify.result", "notify_task", taskID,
			fmt.Sprintf("parcel=%s status=%s", strconv.FormatInt(t.ParcelID, 10), status), operator)
		updated, err := getNotifyTaskByID(ctx, tx, taskID)
		if err == nil {
			result = updated
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ---- Notify send records: 分页查询（脱敏手机号）----

func (svc *Service) ListNotifySendRecords(ctx context.Context, taskID, parcelID int64, page, pageSize int) ([]*NotifySendRecord, int64, error) {
	list, total, err := listNotifySendRecords(ctx, svc.store.db, taskID, parcelID, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	for _, r := range list {
		r.Phone = maskPhone(r.Phone)
	}
	return list, total, nil
}

// ---- 自动生成：首次通知 ----

// createFirstNotifyTask 包裹入库后生成首次通知任务（事务内调用）。
// 模板缺失或当日已存在（UNIQUE 约束）时静默跳过，不影响入库事务。
func (svc *Service) createFirstNotifyTask(ctx context.Context, tx DBTX, p *Parcel, operator string) {
	tmpl, err := getEnabledNotifyTemplateByType(ctx, tx, NotifyTypeFirst)
	if err != nil {
		// 无可用模板，跳过
		return
	}
	shelfCode := ""
	if p.ShelfID != nil {
		if sh, err := getShelfByID(ctx, tx, *p.ShelfID); err == nil {
			shelfCode = sh.Code
		}
	}
	in := notifyTaskInput{
		parcelID:       p.ID,
		templateID:     tmpl.ID,
		typ:            NotifyTypeFirst,
		channel:        tmpl.Channel,
		title:          tmpl.Title,
		content:        renderNotifyContent(tmpl.Content, p.WaybillNo, p.RecipientName, p.PickupCode, shelfCode),
		waybillNo:      p.WaybillNo,
		recipientName:  p.RecipientName,
		recipientPhone: p.RecipientPhone,
		operator:       operator,
	}
	task, err := insertNotifyTask(ctx, tx, in)
	if err != nil {
		// UNIQUE 约束：当日已生成，忽略
		if errIsUniqueViolation(err) {
			return
		}
		return
	}
	_ = task
	_ = logOperation(ctx, tx, "notify.create", "notify_task", task.ID,
		fmt.Sprintf("parcel=%s waybill=%s type=first", strconv.FormatInt(p.ID, 10), p.WaybillNo), operator)
}

// ---- 自动生成：超时提醒 ----

// defaultReminderOverdueHours 超过该小时数未取件则可发起提醒
const defaultReminderOverdueHours = 72

// GenerateReminders 为超时未取的包裹生成提醒任务。
//
// 状态校验与任务写入在同一事务内完成（Store 限定单连接，事务期间独占连接，
// 取件核销/退回等写事务无法插入到两者之间），避免并发下已取件或已退回的包裹
// 仍被写入新的提醒任务。同一包裹同一类型每日唯一由数据库 UNIQUE 约束保障。
//
// 返回新生成的任务数。overdueHours<=0 时使用默认值。
// 批量写入过程中，除「当日唯一冲突」外，任一包裹的写入异常都会以错误返回，
// 不再静默忽略，使调用方可感知失败并按需重试（重跑幂等：当日已生成的会被跳过）。
func (svc *Service) GenerateReminders(ctx context.Context, overdueHours int, operator string) (int, error) {
	if overdueHours <= 0 {
		overdueHours = defaultReminderOverdueHours
	}
	candidates, err := listReminderCandidates(ctx, svc.store.db, overdueHours, 500)
	if err != nil {
		return 0, err
	}
	if len(candidates) == 0 {
		return 0, nil
	}
	tmpl, err := getEnabledNotifyTemplateByType(ctx, svc.store.db, NotifyTypeReminder)
	if err != nil {
		return 0, nil // 无提醒模板，跳过
	}
	created := 0
	for _, c := range candidates {
		ok, err := svc.generateReminderForCandidate(ctx, c, tmpl, operator)
		if err != nil {
			// 非「每日唯一」冲突的写入异常需向调用方暴露，避免静默失败导致审计不完整
			return created, err
		}
		if ok {
			created++
		}
	}
	return created, nil
}

// generateReminderForCandidate 在单个事务内完成「校验包裹状态 + 写入提醒任务 + 审计」，
// 确保校验与写入原子，杜绝并发下读到已取件/已退回的陈旧状态。
//
// 返回 (是否新增任务, 错误)。下列预期情况返回 ok=false 且 err=nil（跳过，非失败）：
//   - 包裹在校验前已被归档/删除（no rows）；
//   - 包裹已被取件核销或退回（不可通知状态）；
//   - 当日已生成同类型任务（UNIQUE 约束冲突）。
//
// 其它写入异常返回 err，由调用方决定是否中止批量。
func (svc *Service) generateReminderForCandidate(ctx context.Context, c reminderCandidate, tmpl *NotifyTemplate, operator string) (bool, error) {
	created := false
	err := svc.store.WithTx(ctx, func(tx DBTX) error {
		// 事务内重新校验包裹状态：与任务写入同事务，杜绝并发下读到已取件/已退回的陈旧状态
		p, err := getParcelByID(ctx, tx, c.ID)
		if err != nil {
			if isNoRows(err) {
				return nil // 包裹在校验前已归档/删除，跳过
			}
			return err
		}
		if !canNotifyStatus(p.Status) {
			return nil // 已取件/已退回，跳过
		}
		shelfCode := ""
		if p.ShelfID != nil {
			if sh, err := getShelfByID(ctx, tx, *p.ShelfID); err == nil {
				shelfCode = sh.Code
			}
		}
		in := notifyTaskInput{
			parcelID:       c.ID,
			templateID:     tmpl.ID,
			typ:            NotifyTypeReminder,
			channel:        tmpl.Channel,
			title:          tmpl.Title,
			content:        renderNotifyContent(tmpl.Content, c.WaybillNo, c.RecipientName, p.PickupCode, shelfCode),
			waybillNo:      c.WaybillNo,
			recipientName:  c.RecipientName,
			recipientPhone: c.RecipientPhone,
			operator:       operator,
		}
		task, err := insertNotifyTask(ctx, tx, in)
		if err != nil {
			if errIsUniqueViolation(err) {
				return nil // 当日已生成，跳过
			}
			return err // 其它写入异常，交由调用方处理
		}
		_ = logOperation(ctx, tx, "notify.create", "notify_task", task.ID,
			fmt.Sprintf("parcel=%s waybill=%s type=reminder", strconv.FormatInt(c.ID, 10), c.WaybillNo), operator)
		created = true
		return nil
	})
	return created, err
}

// ---- 通知统计 ----

// NotifyStats 通知统计
type NotifyStats struct {
	TodaySent        int64   `json:"today_sent"`         // 今日发送量
	TodayFailed      int64   `json:"today_failed"`       // 今日失败量
	NotifiedTotal    int64   `json:"notified_total"`     // 累计通知包裹数
	NotifiedPicked   int64   `json:"notified_picked"`    // 通知后已取件包裹数
	NotifyPickupRate float64 `json:"notify_pickup_rate"` // 通知后取件率（0~1）
}

func (svc *Service) NotifyStats(ctx context.Context) (*NotifyStats, error) {
	s := &NotifyStats{}
	queries := []struct {
		dst *int64
		sql string
	}{
		{&s.TodaySent, `SELECT COUNT(*) FROM notify_send_records WHERE date(created_at)=date('now')`},
		{&s.TodayFailed, `SELECT COUNT(*) FROM notify_send_records WHERE status='failed' AND date(created_at)=date('now')`},
		{&s.NotifiedTotal, `SELECT COUNT(DISTINCT parcel_id) FROM notify_tasks`},
		{&s.NotifiedPicked, `SELECT COUNT(DISTINCT t.parcel_id) FROM notify_tasks t JOIN parcels p ON p.id=t.parcel_id WHERE p.status='picked'`},
	}
	for _, q := range queries {
		if err := svc.store.db.QueryRowContext(ctx, q.sql).Scan(q.dst); err != nil {
			return nil, fmt.Errorf("notify stats: %w", err)
		}
	}
	if s.NotifiedTotal > 0 {
		s.NotifyPickupRate = float64(s.NotifiedPicked) / float64(s.NotifiedTotal)
	}
	return s, nil
}

// ---- validation helpers ----

func validNotifyType(s string) bool {
	return s == NotifyTypeFirst || s == NotifyTypeReminder
}

func validNotifyStatus(s string) bool {
	switch s {
	case NotifyStatusPending, NotifyStatusSuccess, NotifyStatusFailed:
		return true
	}
	return false
}

func validateNotifyTemplate(t *NotifyTemplate) error {
	t.Code = strings.ToUpper(strings.TrimSpace(t.Code))
	if t.Code == "" {
		return errf(CodeInvalidParam, "code is required")
	}
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		return errf(CodeInvalidParam, "name is required")
	}
	if !validNotifyType(t.Type) {
		return errf(CodeInvalidParam, "type must be first or reminder")
	}
	t.Channel = strings.TrimSpace(t.Channel)
	if t.Channel == "" {
		t.Channel = NotifyChannelSMS
	}
	t.Content = strings.TrimSpace(t.Content)
	if t.Content == "" {
		return errf(CodeInvalidParam, "content is required")
	}
	return nil
}

// =============================================================================
// validation helpers
// =============================================================================

func validateResident(r *Resident) error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		return errf(CodeInvalidParam, "name is required")
	}
	r.Phone = strings.TrimSpace(r.Phone)
	if !phoneRe.MatchString(r.Phone) {
		return errf(CodeInvalidParam, "phone must be 11 digits starting with 1")
	}
	r.Room = strings.TrimSpace(r.Room)
	return nil
}

func validateCourier(c *CourierCompany) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return errf(CodeInvalidParam, "name is required")
	}
	c.Code = strings.ToUpper(strings.TrimSpace(c.Code))
	if c.Code == "" {
		return errf(CodeInvalidParam, "code is required")
	}
	return nil
}

func validateShelf(sh *Shelf) error {
	sh.Code = strings.TrimSpace(sh.Code)
	if sh.Code == "" {
		return errf(CodeInvalidParam, "code is required")
	}
	if sh.Capacity <= 0 {
		return errf(CodeInvalidParam, "capacity must be positive")
	}
	return nil
}

func validateRecipient(name, phone string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errf(CodeInvalidParam, "recipient_name is required")
	}
	if !phoneRe.MatchString(strings.TrimSpace(phone)) {
		return errf(CodeInvalidParam, "recipient_phone must be 11 digits starting with 1")
	}
	return nil
}

func validateParcelStore(p *Parcel) error {
	p.WaybillNo = strings.TrimSpace(p.WaybillNo)
	if !waybillRe.MatchString(p.WaybillNo) {
		return errf(CodeInvalidParam, "waybill_no must be 6-40 alphanumeric chars")
	}
	if err := validateRecipient(p.RecipientName, p.RecipientPhone); err != nil {
		return err
	}
	if p.shelfIDVal() == 0 {
		return errf(CodeInvalidParam, "shelf_id is required")
	}
	return nil
}

func validStatus(s string) bool {
	switch s {
	case StatusStored, StatusPicked, StatusReturned, StatusStranded:
		return true
	}
	return false
}

// pickup code generation

func generatePickupCode() (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	n := binary.BigEndian.Uint32(b[:]) % 1000000
	return fmt.Sprintf("%06d", n), nil
}

func uniquePickupCode(ctx context.Context, db DBTX) (string, error) {
	for i := 0; i < 8; i++ {
		code, err := generatePickupCode()
		if err != nil {
			return "", err
		}
		var exists int64
		err = db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM parcels WHERE pickup_code=? AND status=?`, code, StatusStored).Scan(&exists)
		if err != nil {
			return "", err
		}
		if exists == 0 {
			return code, nil
		}
	}
	return generatePickupCode()
}

func maskPhone(p string) string {
	if len(p) < 7 {
		return p
	}
	return p[:3] + "****" + p[len(p)-4:]
}

func wrapNotFound(err error, kind string) error {
	if isNoRows(err) {
		return errf(CodeNotFound, "%s not found", kind)
	}
	return err
}

// renderNotifyContent 渲染通知模板占位符
func renderNotifyContent(tmpl string, waybillNo, recipientName, pickupCode, shelfCode string) string {
	out := tmpl
	out = strings.ReplaceAll(out, "{{waybill_no}}", waybillNo)
	out = strings.ReplaceAll(out, "{{recipient_name}}", recipientName)
	out = strings.ReplaceAll(out, "{{pickup_code}}", pickupCode)
	out = strings.ReplaceAll(out, "{{shelf_code}}", shelfCode)
	return out
}
