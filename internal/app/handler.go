package app

import (
	"context"
	"net/http"
	"strconv"
	"strings"
)

// API 持有业务服务并承载所有 HTTP 处理方法
type API struct {
	svc *Service
}

func NewAPI(svc *Service) *API { return &API{svc: svc} }

func parsePage(r *http.Request) (int, int) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	size, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if size <= 0 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	return page, size
}

func parseID(r *http.Request, key string) (int64, error) {
	v := r.PathValue(key)
	if v == "" {
		return 0, errf(CodeInvalidParam, "missing %s", key)
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil || id <= 0 {
		return 0, errf(CodeInvalidParam, "invalid %s: %s", key, v)
	}
	return id, nil
}

func operatorFrom(r *http.Request) string {
	if op := strings.TrimSpace(r.Header.Get("X-Operator")); op != "" {
		return op
	}
	return "system"
}

func writePage(w http.ResponseWriter, list any, total int64, page, size int) {
	writeOK(w, Page{List: list, Total: total, Page: page, PageSize: size})
}

func writeCreated(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusCreated, Response{Code: CodeOK, Message: "created", Data: data})
}

func writeArchived(w http.ResponseWriter) { writeOK(w, map[string]any{"archived": true}) }

// 通用处理器：消除 get/archive/list 的重复样板
func getByID[T any](w http.ResponseWriter, r *http.Request, fn func(context.Context, int64) (T, error)) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := fn(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

func archiveByID(w http.ResponseWriter, r *http.Request, fn func(context.Context, int64, string) error) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if err := fn(r.Context(), id, operatorFrom(r)); err != nil {
		writeError(w, err)
		return
	}
	writeArchived(w)
}

func listAll[T any](w http.ResponseWriter, r *http.Request, fn func(context.Context, int, int) ([]T, int64, error)) {
	page, size := parsePage(r)
	list, total, err := fn(r.Context(), page, size)
	if err != nil {
		writeError(w, err)
		return
	}
	writePage(w, list, total, page, size)
}

// Residents
type residentReq struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
	Room  string `json:"room"`
}

func (a *API) CreateResident(w http.ResponseWriter, r *http.Request) {
	var req residentReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	out, err := a.svc.CreateResident(r.Context(), &Resident{Name: req.Name, Phone: req.Phone, Room: req.Room}, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeCreated(w, out)
}

func (a *API) GetResident(w http.ResponseWriter, r *http.Request) { getByID(w, r, a.svc.GetResident) }
func (a *API) ListResidents(w http.ResponseWriter, r *http.Request) {
	listAll(w, r, a.svc.ListResidents)
}

func (a *API) UpdateResident(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req residentReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	out, err := a.svc.UpdateResident(r.Context(), &Resident{ID: id, Name: req.Name, Phone: req.Phone, Room: req.Room}, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

func (a *API) ArchiveResident(w http.ResponseWriter, r *http.Request) {
	archiveByID(w, r, a.svc.ArchiveResident)
}

// Couriers
type courierReq struct {
	Name    string `json:"name"`
	Code    string `json:"code"`
	Contact string `json:"contact"`
	Phone   string `json:"phone"`
}

func (a *API) CreateCourier(w http.ResponseWriter, r *http.Request) {
	var req courierReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	c := &CourierCompany{Name: req.Name, Code: req.Code, Contact: req.Contact, Phone: req.Phone}
	out, err := a.svc.CreateCourier(r.Context(), c, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeCreated(w, out)
}

func (a *API) GetCourier(w http.ResponseWriter, r *http.Request) { getByID(w, r, a.svc.GetCourier) }

func (a *API) ListCouriers(w http.ResponseWriter, r *http.Request) {
	page, size := parsePage(r)
	include := r.URL.Query().Get("archived") == "1"
	list, total, err := a.svc.ListCouriers(r.Context(), page, size, include)
	if err != nil {
		writeError(w, err)
		return
	}
	writePage(w, list, total, page, size)
}

func (a *API) UpdateCourier(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req courierReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	c := &CourierCompany{ID: id, Name: req.Name, Code: req.Code, Contact: req.Contact, Phone: req.Phone}
	out, err := a.svc.UpdateCourier(r.Context(), c, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

func (a *API) ArchiveCourier(w http.ResponseWriter, r *http.Request) {
	archiveByID(w, r, a.svc.ArchiveCourier)
}

// Shelves
type shelfReq struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Capacity int    `json:"capacity"`
	Enabled  *bool  `json:"enabled"`
}

func shelfEnabled(req *shelfReq) bool {
	if req.Enabled != nil {
		return *req.Enabled
	}
	return true
}

func (a *API) CreateShelf(w http.ResponseWriter, r *http.Request) {
	var req shelfReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	sh := &Shelf{Code: req.Code, Name: req.Name, Capacity: req.Capacity, Enabled: shelfEnabled(&req)}
	out, err := a.svc.CreateShelf(r.Context(), sh, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeCreated(w, out)
}

func (a *API) GetShelf(w http.ResponseWriter, r *http.Request)    { getByID(w, r, a.svc.GetShelf) }
func (a *API) ListShelves(w http.ResponseWriter, r *http.Request) { listAll(w, r, a.svc.ListShelves) }

func (a *API) UpdateShelf(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req shelfReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	sh := &Shelf{ID: id, Code: req.Code, Name: req.Name, Capacity: req.Capacity, Enabled: shelfEnabled(&req)}
	out, err := a.svc.UpdateShelf(r.Context(), sh, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

func (a *API) ArchiveShelf(w http.ResponseWriter, r *http.Request) {
	archiveByID(w, r, a.svc.ArchiveShelf)
}

// Parcels
type parcelReq struct {
	WaybillNo      string `json:"waybill_no"`
	ResidentID     *int64 `json:"resident_id"`
	CourierID      *int64 `json:"courier_id"`
	ShelfID        int64  `json:"shelf_id"`
	RecipientName  string `json:"recipient_name"`
	RecipientPhone string `json:"recipient_phone"`
}

func (a *API) StoreParcel(w http.ResponseWriter, r *http.Request) {
	var req parcelReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	p := &Parcel{
		WaybillNo: req.WaybillNo, ResidentID: req.ResidentID, CourierID: req.CourierID,
		ShelfID: &req.ShelfID, RecipientName: req.RecipientName, RecipientPhone: req.RecipientPhone,
	}
	out, err := a.svc.StoreParcel(r.Context(), p, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, Response{Code: CodeOK, Message: "stored", Data: out})
}

func (a *API) GetParcel(w http.ResponseWriter, r *http.Request) { getByID(w, r, a.svc.GetParcel) }

func (a *API) UpdateParcel(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req parcelReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	p := &Parcel{ID: id, RecipientName: req.RecipientName, RecipientPhone: req.RecipientPhone, ResidentID: req.ResidentID, CourierID: req.CourierID}
	out, err := a.svc.UpdateParcel(r.Context(), p, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

func (a *API) ArchiveParcel(w http.ResponseWriter, r *http.Request) {
	archiveByID(w, r, a.svc.ArchiveParcel)
}

func (a *API) ListParcels(w http.ResponseWriter, r *http.Request) {
	page, size := parsePage(r)
	q := r.URL.Query()
	f := parcelFilter{
		WaybillNo:  strings.TrimSpace(q.Get("waybill_no")),
		PhoneLast4: strings.TrimSpace(q.Get("phone_last4")),
		StoredDate: strings.TrimSpace(q.Get("stored_date")),
		Status:     strings.TrimSpace(q.Get("status")),
	}
	f.CourierID, _ = strconv.ParseInt(q.Get("courier_id"), 10, 64)
	f.ShelfID, _ = strconv.ParseInt(q.Get("shelf_id"), 10, 64)
	list, total, err := a.svc.ListParcels(r.Context(), f, page, size)
	if err != nil {
		writeError(w, err)
		return
	}
	writePage(w, list, total, page, size)
}

// Pickup / verification
type pickupReq struct {
	PickupCode string `json:"pickup_code"`
	Terminal   string `json:"terminal"`
}

func (a *API) Pickup(w http.ResponseWriter, r *http.Request) {
	var req pickupReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	rec, err := a.svc.Pickup(r.Context(), req.PickupCode, req.Terminal, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, rec)
}

func (a *API) ListPickupRecords(w http.ResponseWriter, r *http.Request) {
	page, size := parsePage(r)
	var parcelID int64
	if v := r.URL.Query().Get("parcel_id"); v != "" {
		parcelID, _ = strconv.ParseInt(v, 10, 64)
	}
	list, total, err := a.svc.ListPickupRecords(r.Context(), parcelID, page, size)
	if err != nil {
		writeError(w, err)
		return
	}
	writePage(w, list, total, page, size)
}

// Parcel operations: move / return / stranded
type moveReq struct {
	TargetShelfID int64 `json:"target_shelf_id"`
}

func (a *API) MoveParcel(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req moveReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	out, err := a.svc.MoveParcel(r.Context(), id, req.TargetShelfID, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

type reasonReq struct {
	Reason string `json:"reason"`
}

func (a *API) ReturnParcel(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req reasonReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	out, err := a.svc.ReturnParcel(r.Context(), id, req.Reason, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

func (a *API) MarkStranded(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req reasonReq
	if r.ContentLength != 0 {
		if derr := decodeJSON(r, &req); derr != nil {
			writeError(w, derr)
			return
		}
	}
	if req.Reason == "" {
		req.Reason = r.URL.Query().Get("reason")
	}
	out, err := a.svc.MarkStranded(r.Context(), id, req.Reason, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

// Notifications: templates
type notifyTemplateReq struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Channel string `json:"channel"`
	Title   string `json:"title"`
	Content string `json:"content"`
	Enabled *bool  `json:"enabled"`
}

func tmplEnabled(req *notifyTemplateReq) bool {
	if req.Enabled != nil {
		return *req.Enabled
	}
	return true
}

func (a *API) CreateNotifyTemplate(w http.ResponseWriter, r *http.Request) {
	var req notifyTemplateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	t := &NotifyTemplate{Code: req.Code, Name: req.Name, Type: req.Type, Channel: req.Channel, Title: req.Title, Content: req.Content, Enabled: tmplEnabled(&req)}
	out, err := a.svc.CreateNotifyTemplate(r.Context(), t, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeCreated(w, out)
}

func (a *API) GetNotifyTemplate(w http.ResponseWriter, r *http.Request) {
	getByID(w, r, a.svc.GetNotifyTemplate)
}

func (a *API) ListNotifyTemplates(w http.ResponseWriter, r *http.Request) {
	page, size := parsePage(r)
	typ := strings.TrimSpace(r.URL.Query().Get("type"))
	list, total, err := a.svc.ListNotifyTemplates(r.Context(), typ, page, size)
	if err != nil {
		writeError(w, err)
		return
	}
	writePage(w, list, total, page, size)
}

func (a *API) UpdateNotifyTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req notifyTemplateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	t := &NotifyTemplate{ID: id, Code: req.Code, Name: req.Name, Type: req.Type, Channel: req.Channel, Title: req.Title, Content: req.Content, Enabled: tmplEnabled(&req)}
	out, err := a.svc.UpdateNotifyTemplate(r.Context(), t, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

func (a *API) ArchiveNotifyTemplate(w http.ResponseWriter, r *http.Request) {
	archiveByID(w, r, a.svc.ArchiveNotifyTemplate)
}

// Notifications: tasks
func (a *API) ListNotifyTasks(w http.ResponseWriter, r *http.Request) {
	page, size := parsePage(r)
	q := r.URL.Query()
	f := notifyTaskFilter{
		Type:       strings.TrimSpace(q.Get("type")),
		Status:     strings.TrimSpace(q.Get("status")),
		NotifyDate: strings.TrimSpace(q.Get("notify_date")),
	}
	f.ParcelID, _ = strconv.ParseInt(q.Get("parcel_id"), 10, 64)
	list, total, err := a.svc.ListNotifyTasks(r.Context(), f, page, size)
	if err != nil {
		writeError(w, err)
		return
	}
	writePage(w, list, total, page, size)
}

// 手动补发：POST /api/v1/notify/tasks/{id}/resend
func (a *API) ResendNotifyTask(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := a.svc.ResendNotifyTask(r.Context(), id, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

// 发送结果登记：POST /api/v1/notify/tasks/{id}/result
type notifyResultReq struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

func (a *API) RegisterNotifyResult(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req notifyResultReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	out, err := a.svc.RegisterNotifyResult(r.Context(), id, req.Status, req.Reason, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

// 发送记录分页查询（脱敏手机号）：GET /api/v1/notify/send-records
func (a *API) ListNotifySendRecords(w http.ResponseWriter, r *http.Request) {
	page, size := parsePage(r)
	q := r.URL.Query()
	var taskID, parcelID int64
	if v := q.Get("task_id"); v != "" {
		taskID, _ = strconv.ParseInt(v, 10, 64)
	}
	if v := q.Get("parcel_id"); v != "" {
		parcelID, _ = strconv.ParseInt(v, 10, 64)
	}
	list, total, err := a.svc.ListNotifySendRecords(r.Context(), taskID, parcelID, page, size)
	if err != nil {
		writeError(w, err)
		return
	}
	writePage(w, list, total, page, size)
}

// 手动触发超时提醒生成：POST /api/v1/notify/reminders/generate
type reminderGenReq struct {
	OverdueHours int `json:"overdue_hours"`
}

func (a *API) GenerateReminders(w http.ResponseWriter, r *http.Request) {
	var req reminderGenReq
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
	}
	n, err := a.svc.GenerateReminders(r.Context(), req.OverdueHours, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, map[string]any{"generated": n})
}

// 通知统计：GET /api/v1/stats/notify
func (a *API) NotifyStats(w http.ResponseWriter, r *http.Request) {
	out, err := a.svc.NotifyStats(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}
