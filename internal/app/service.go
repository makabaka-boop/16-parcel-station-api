package app

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"regexp"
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
		if err := updateParcelShelf(ctx, tx, p.ID, targetShelfID); err != nil {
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
