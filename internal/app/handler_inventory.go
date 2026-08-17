package app

import (
	"net/http"
	"strconv"
	"strings"
)

// Audits 盘点单
type auditCreateReq struct {
	Scope   string `json:"scope"`
	ShelfID int64  `json:"shelf_id"`
}

// POST /api/v1/audits 创建盘点单
func (a *API) CreateAudit(w http.ResponseWriter, r *http.Request) {
	var req auditCreateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	out, err := a.svc.CreateAuditOrder(r.Context(), &CreateAuditOrderRequest{
		Scope:   req.Scope,
		ShelfID: req.ShelfID,
	}, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeCreated(w, out)
}

// GET /api/v1/audits 分页查询盘点单，支持 status/scope/shelf_id 筛选
func (a *API) ListAudits(w http.ResponseWriter, r *http.Request) {
	page, size := parsePage(r)
	q := r.URL.Query()
	shelfID, _ := strconv.ParseInt(q.Get("shelf_id"), 10, 64)
	f := auditFilter{
		Status:  strings.TrimSpace(q.Get("status")),
		Scope:   strings.TrimSpace(q.Get("scope")),
		ShelfID: shelfID,
	}
	list, total, err := a.svc.ListAuditOrders(r.Context(), f, page, size)
	if err != nil {
		writeError(w, err)
		return
	}
	writePage(w, list, total, page, size)
}

// GET /api/v1/audits/{id} 获取盘点单详情
func (a *API) GetAudit(w http.ResponseWriter, r *http.Request) {
	getByID(w, r, a.svc.GetAuditOrder)
}

// GET /api/v1/audits/{id}/items 分页查询盘点明细（系统快照 + 实物登记）
func (a *API) ListAuditItems(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	page, size := parsePage(r)
	list, total, err := a.svc.ListAuditItems(r.Context(), id, page, size)
	if err != nil {
		writeError(w, err)
		return
	}
	writePage(w, list, total, page, size)
}

// auditActualReq 登记盘点实际包裹请求体（audit_id 由 path 注入）
type auditActualReq struct {
	WaybillNo     string `json:"waybill_no"`
	ActualShelfID int64  `json:"actual_shelf_id"`
}

// POST /api/v1/audits/{id}/actual 登记盘点实际包裹
func (a *API) RegisterAuditActual(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req auditActualReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	out, err := a.svc.RegisterAuditActual(r.Context(), &RegisterAuditActualRequest{
		AuditID:       id, // path id 注入
		WaybillNo:     req.WaybillNo,
		ActualShelfID: req.ActualShelfID,
	}, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

// POST /api/v1/audits/{id}/submit 提交盘点单，识别并持久化差异
func (a *API) SubmitAudit(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := a.svc.SubmitAuditOrder(r.Context(), id, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

// GET /api/v1/audits/{id}/discrepancies 分页查询盘点差异，支持 status 筛选
func (a *API) ListAuditDiscrepancies(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	page, size := parsePage(r)
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	list, total, err := a.svc.ListAuditDiscrepancies(r.Context(), id, status, page, size)
	if err != nil {
		writeError(w, err)
		return
	}
	writePage(w, list, total, page, size)
}

// Audit discrepancies 盘点差异
type discConfirmReq struct {
	Action        string `json:"action"`
	TargetShelfID int64  `json:"target_shelf_id"`
	Reason        string `json:"reason"`
}

// POST /api/v1/audit-discrepancies/{id}/confirm 确认（处理）盘点差异
func (a *API) ConfirmAuditDiscrepancy(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req discConfirmReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	out, err := a.svc.ConfirmAuditDiscrepancy(r.Context(), &ConfirmAuditDiscrepancyRequest{
		DiscrepancyID: id, // path id 注入
		Action:        req.Action,
		TargetShelfID: req.TargetShelfID,
		Reason:        req.Reason,
	}, operatorFrom(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

// Stats 盘点统计
// GET /api/v1/stats/audits 返回盘点模块统计概览
func (a *API) StatsAudits(w http.ResponseWriter, r *http.Request) {
	out, err := a.svc.AuditStats(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}
