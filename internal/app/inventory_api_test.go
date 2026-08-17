package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// newTestAPI 复用 newTestStore，构建带日志中间件路由的测试 API。
func newTestAPI(t *testing.T) (*Service, http.Handler) {
	t.Helper()
	s := newTestStore(t)
	svc := NewService(s)
	h := NewRouter(NewAPI(svc), slog.New(slog.NewTextHandler(io.Discard, nil)))
	return svc, h
}

// apiResponse 统一响应信封，data 以 RawMessage 保留供调用方按需反序列化。
type apiResponse struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// itemsPage 盘点明细分页结构（仅用于测试断言）。
type itemsPage struct {
	List     []*AuditItem `json:"list"`
	Total    int64        `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"page_size"`
}

// doRequest 发起带 X-Operator 的 JSON 请求并返回响应记录。body 为空时不发送请求体。
func doRequest(t *testing.T, h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rdr)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Operator", "tester")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeEnvelope(t *testing.T, rec *httptest.ResponseRecorder) apiResponse {
	t.Helper()
	var resp apiResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response status=%d body=%s: %v", rec.Code, rec.Body.String(), err)
	}
	return resp
}

// decodeData 解析统一响应的 data 字段为目标类型。
func decodeData[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	env := decodeEnvelope(t, rec)
	var v T
	if err := json.Unmarshal(env.Data, &v); err != nil {
		t.Fatalf("decode data: %v (body=%s)", err, rec.Body.String())
	}
	return v
}

// discPage 差异记录分页结构（仅用于测试断言）。
type discPage struct {
	List     []*DiscrepancyRecord `json:"list"`
	Total    int64                `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"page_size"`
}

// listDiscrepanciesHTTP 通过 HTTP 拉取盘点差异并按类型筛选返回首条命中。
func listDiscrepanciesHTTP(t *testing.T, h http.Handler, auditID int64, status, dtype string) *DiscrepancyRecord {
	t.Helper()
	target := fmt.Sprintf("/api/v1/audits/%d/discrepancies?page=1&page_size=100", auditID)
	if status != "" {
		target += "&status=" + status
	}
	rec := doRequest(t, h, http.MethodGet, target, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list discrepancies status=%d body=%s", rec.Code, rec.Body.String())
	}
	page := decodeData[discPage](t, rec)
	for _, d := range page.List {
		if d.Type == dtype {
			return d
		}
	}
	t.Fatalf("discrepancy type=%s not found among %d records", dtype, len(page.List))
	return nil
}

// TestAuditCreateSingleHTTP: POST /api/v1/audits single 创建后断言 shelf_snapshot 与 audit_items 快照。
func TestAuditCreateSingleHTTP(t *testing.T) {
	svc, h := newTestAPI(t)
	ctx := context.Background()

	// 准备货架与在架包裹
	shelf := &Shelf{Code: "T1-01", Capacity: 5, Enabled: true}
	if _, err := svc.CreateShelf(ctx, shelf, "tester"); err != nil {
		t.Fatalf("create shelf: %v", err)
	}
	p := &Parcel{WaybillNo: "SNAP0001", ShelfID: &shelf.ID, RecipientName: "测试", RecipientPhone: "13800138000"}
	if _, err := svc.StoreParcel(ctx, p, "tester"); err != nil {
		t.Fatalf("store parcel: %v", err)
	}

	// 创建 single 盘点单
	body := fmt.Sprintf(`{"scope":"single","shelf_id":%d}`, shelf.ID)
	rec := doRequest(t, h, http.MethodPost, "/api/v1/audits", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create audit status=%d body=%s", rec.Code, rec.Body.String())
	}
	a := decodeData[AuditOrder](t, rec)
	if a.Scope != AuditScopeSingle || a.ShelfID == nil || *a.ShelfID != shelf.ID {
		t.Fatalf("audit scope=%s shelfID=%v want single/%d", a.Scope, a.ShelfID, shelf.ID)
	}
	if a.ParcelCount != 1 {
		t.Fatalf("parcel_count=%d, want 1", a.ParcelCount)
	}

	// 断言 shelf_snapshot：货架占用快照记录当前 used=1
	var snap []shelfSnapshotEntry
	if err := json.Unmarshal([]byte(a.ShelfSnapshot), &snap); err != nil {
		t.Fatalf("decode shelf_snapshot: %v", err)
	}
	if len(snap) != 1 || snap[0].ShelfID != shelf.ID || snap[0].Used != 1 || snap[0].Capacity != shelf.Capacity {
		t.Fatalf("shelf_snapshot=%+v", snap)
	}

	// 断言 audit_items 快照：GET /api/v1/audits/{id}/items
	itemRec := doRequest(t, h, http.MethodGet, fmt.Sprintf("/api/v1/audits/%d/items", a.ID), "")
	if itemRec.Code != http.StatusOK {
		t.Fatalf("list items status=%d body=%s", itemRec.Code, itemRec.Body.String())
	}
	page := decodeData[itemsPage](t, itemRec)
	if page.Total != 1 || len(page.List) != 1 {
		t.Fatalf("items total=%d len=%d, want 1", page.Total, len(page.List))
	}
	it := page.List[0]
	if it.WaybillNo != p.WaybillNo || it.HasPhysical || it.DiscrepancyType != "" {
		t.Fatalf("audit item=%+v", it)
	}
	if it.SnapshotShelfID == nil || *it.SnapshotShelfID != shelf.ID || it.SnapshotShelfCode != shelf.Code {
		t.Fatalf("item snapshot shelf=%v code=%q", it.SnapshotShelfID, it.SnapshotShelfCode)
	}
}

// TestAuditCreateSingleConflictHTTP: 同货架第二次创建 single 盘点单应返回 conflict。
func TestAuditCreateSingleConflictHTTP(t *testing.T) {
	svc, h := newTestAPI(t)
	ctx := context.Background()

	shelf := &Shelf{Code: "T2-01", Capacity: 5, Enabled: true}
	if _, err := svc.CreateShelf(ctx, shelf, "tester"); err != nil {
		t.Fatalf("create shelf: %v", err)
	}
	if _, err := svc.StoreParcel(ctx, &Parcel{WaybillNo: "CONF0001", ShelfID: &shelf.ID, RecipientName: "测试", RecipientPhone: "13800138000"}, "tester"); err != nil {
		t.Fatalf("store parcel: %v", err)
	}

	body := fmt.Sprintf(`{"scope":"single","shelf_id":%d}`, shelf.ID)
	rec := doRequest(t, h, http.MethodPost, "/api/v1/audits", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("first create status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 同货架第二次创建应返回 conflict（DB 唯一索引 + 服务层冲突检测）
	rec2 := doRequest(t, h, http.MethodPost, "/api/v1/audits", body)
	if rec2.Code != http.StatusConflict {
		t.Fatalf("second create status=%d, want %d (body=%s)", rec2.Code, http.StatusConflict, rec2.Body.String())
	}
	env := decodeEnvelope(t, rec2)
	if env.Code != CodeConflict {
		t.Fatalf("error code=%d, want %d", env.Code, CodeConflict)
	}
}

// TestAuditAllSubmitDiscrepanciesHTTP: 创建 all 盘点、登记实物并提交后断言
// missing/extra/shelf_mismatch 三类差异均存在。
func TestAuditAllSubmitDiscrepanciesHTTP(t *testing.T) {
	svc, h := newTestAPI(t)
	ctx := context.Background()

	// 两个货架，各放一个在架包裹
	s1 := &Shelf{Code: "T3-01", Capacity: 5, Enabled: true}
	s2 := &Shelf{Code: "T3-02", Capacity: 5, Enabled: true}
	if _, err := svc.CreateShelf(ctx, s1, "tester"); err != nil {
		t.Fatalf("create shelf s1: %v", err)
	}
	if _, err := svc.CreateShelf(ctx, s2, "tester"); err != nil {
		t.Fatalf("create shelf s2: %v", err)
	}
	p1 := &Parcel{WaybillNo: "ALLP0001", ShelfID: &s1.ID, RecipientName: "甲", RecipientPhone: "13800138000"}
	p2 := &Parcel{WaybillNo: "ALLP0002", ShelfID: &s2.ID, RecipientName: "乙", RecipientPhone: "13800138001"}
	if _, err := svc.StoreParcel(ctx, p1, "tester"); err != nil {
		t.Fatalf("store p1: %v", err)
	}
	if _, err := svc.StoreParcel(ctx, p2, "tester"); err != nil {
		t.Fatalf("store p2: %v", err)
	}

	// 创建 all 盘点单
	rec := doRequest(t, h, http.MethodPost, "/api/v1/audits", `{"scope":"all"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create all audit status=%d body=%s", rec.Code, rec.Body.String())
	}
	a := decodeData[AuditOrder](t, rec)
	if a.Scope != AuditScopeAll || a.ParcelCount != 2 {
		t.Fatalf("audit scope=%s parcels=%d, want all/2", a.Scope, a.ParcelCount)
	}

	// 登记实物，构造三类差异：
	//   - p1 不登记 → missing（系统有实物无）
	//   - p2 登记到 s1（系统在 s2）→ shelf_mismatch
	//   - EXTRA0001 系统无此包裹 → extra
	registerActual := func(waybill string, shelfID int64) {
		body := fmt.Sprintf(`{"waybill_no":%q,"actual_shelf_id":%d}`, waybill, shelfID)
		ar := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/actual", a.ID), body)
		if ar.Code != http.StatusOK {
			t.Fatalf("register actual %s status=%d body=%s", waybill, ar.Code, ar.Body.String())
		}
	}
	registerActual(p2.WaybillNo, s1.ID) // shelf_mismatch
	registerActual("EXTRA0001", s1.ID)  // extra

	// 提交盘点单，识别并持久化差异
	sub := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/submit", a.ID), "")
	if sub.Code != http.StatusOK {
		t.Fatalf("submit status=%d body=%s", sub.Code, sub.Body.String())
	}
	submitted := decodeData[AuditOrder](t, sub)
	if submitted.Status != AuditSubmitted {
		t.Fatalf("status=%s, want submitted", submitted.Status)
	}
	if submitted.MissingCount < 1 {
		t.Fatalf("missing_count=%d, want >=1", submitted.MissingCount)
	}
	if submitted.ExtraCount < 1 {
		t.Fatalf("extra_count=%d, want >=1", submitted.ExtraCount)
	}
	if submitted.MismatchCount < 1 {
		t.Fatalf("mismatch_count=%d, want >=1", submitted.MismatchCount)
	}
}

// TestAuditConfirmMoveHTTP: 对 shelf_mismatch 差异执行 action=move，断言同一操作后包裹
// shelf_id 已迁至目标货架，且源货架 used-1、目标货架 used+1。
func TestAuditConfirmMoveHTTP(t *testing.T) {
	svc, h := newTestAPI(t)
	ctx := context.Background()

	src := &Shelf{Code: "M-01", Capacity: 5, Enabled: true}
	dst := &Shelf{Code: "M-02", Capacity: 5, Enabled: true}
	if _, err := svc.CreateShelf(ctx, src, "tester"); err != nil {
		t.Fatalf("create src shelf: %v", err)
	}
	if _, err := svc.CreateShelf(ctx, dst, "tester"); err != nil {
		t.Fatalf("create dst shelf: %v", err)
	}
	// 包裹系统登记在 src，盘点实物登记在 dst → shelf_mismatch
	p := &Parcel{WaybillNo: "MOVE0001", ShelfID: &src.ID, RecipientName: "移架", RecipientPhone: "13800138000"}
	if _, err := svc.StoreParcel(ctx, p, "tester"); err != nil {
		t.Fatalf("store parcel: %v", err)
	}

	// 创建 all 盘点单
	rec := doRequest(t, h, http.MethodPost, "/api/v1/audits", `{"scope":"all"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create audit status=%d body=%s", rec.Code, rec.Body.String())
	}
	a := decodeData[AuditOrder](t, rec)

	// 实物登记到 dst（系统在 src）→ shelf_mismatch
	body := fmt.Sprintf(`{"waybill_no":%q,"actual_shelf_id":%d}`, p.WaybillNo, dst.ID)
	ar := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/actual", a.ID), body)
	if ar.Code != http.StatusOK {
		t.Fatalf("register actual status=%d body=%s", ar.Code, ar.Body.String())
	}

	// 提交，识别 shelf_mismatch 差异
	sub := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/submit", a.ID), "")
	if sub.Code != http.StatusOK {
		t.Fatalf("submit status=%d body=%s", sub.Code, sub.Body.String())
	}
	submitted := decodeData[AuditOrder](t, sub)
	if submitted.MismatchCount != 1 || submitted.PendingCount != 1 {
		t.Fatalf("submitted mismatch=%d pending=%d, want 1/1", submitted.MismatchCount, submitted.PendingCount)
	}

	// 定位 shelf_mismatch 差异记录
	dr := listDiscrepanciesHTTP(t, h, a.ID, DiscPending, DiscShelfMismatch)

	// 处理差异：移架到 dst（实物所在货架）
	cb := fmt.Sprintf(`{"action":"move","target_shelf_id":%d,"reason":"移至实物所在货架"}`, dst.ID)
	cr := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audit-discrepancies/%d/confirm", dr.ID), cb)
	if cr.Code != http.StatusOK {
		t.Fatalf("confirm move status=%d body=%s", cr.Code, cr.Body.String())
	}
	confirmed := decodeData[AuditOrder](t, cr)
	if confirmed.Status != AuditConfirmed {
		t.Fatalf("audit status=%s, want confirmed", confirmed.Status)
	}

	// 断言包裹已迁至目标货架
	moved, err := svc.GetParcel(ctx, p.ID)
	if err != nil {
		t.Fatalf("get parcel: %v", err)
	}
	if moved.ShelfID == nil || *moved.ShelfID != dst.ID {
		t.Fatalf("parcel shelf_id=%v, want %d", moved.ShelfID, dst.ID)
	}
	// 断言同一操作后源货架 used-1、目标货架 used+1
	srcSh, _ := svc.GetShelf(ctx, src.ID)
	dstSh, _ := svc.GetShelf(ctx, dst.ID)
	if srcSh.Used != 0 {
		t.Fatalf("src used=%d, want 0", srcSh.Used)
	}
	if dstSh.Used != 1 {
		t.Fatalf("dst used=%d, want 1", dstSh.Used)
	}
}

// TestAuditConfirmActionsHTTP: 分别测试 correct_capacity 修正货架 used、mark_exception 将
// stored 包裹标记为 stranded。
func TestAuditConfirmActionsHTTP(t *testing.T) {
	t.Run("correct_capacity", func(t *testing.T) {
		svc, h := newTestAPI(t)
		ctx := context.Background()

		sh := &Shelf{Code: "CC-01", Capacity: 5, Enabled: true}
		if _, err := svc.CreateShelf(ctx, sh, "tester"); err != nil {
			t.Fatalf("create shelf: %v", err)
		}
		// 系统在架 1 件 → used=1
		p := &Parcel{WaybillNo: "CC0001", ShelfID: &sh.ID, RecipientName: "容", RecipientPhone: "13800138000"}
		if _, err := svc.StoreParcel(ctx, p, "tester"); err != nil {
			t.Fatalf("store parcel: %v", err)
		}

		// 创建 all 盘点单
		rec := doRequest(t, h, http.MethodPost, "/api/v1/audits", `{"scope":"all"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create audit status=%d body=%s", rec.Code, rec.Body.String())
		}
		a := decodeData[AuditOrder](t, rec)

		// 登记实物：p 在 sh（一致），EXTRACC01 也在 sh（实物有系统无 → extra）
		reg := func(waybill string, shelfID int64) {
			b := fmt.Sprintf(`{"waybill_no":%q,"actual_shelf_id":%d}`, waybill, shelfID)
			r := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/actual", a.ID), b)
			if r.Code != http.StatusOK {
				t.Fatalf("register actual %s status=%d body=%s", waybill, r.Code, r.Body.String())
			}
		}
		reg(p.WaybillNo, sh.ID)
		reg("EXTRACC01", sh.ID)

		// 提交 → extra 差异
		sub := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/submit", a.ID), "")
		if sub.Code != http.StatusOK {
			t.Fatalf("submit status=%d body=%s", sub.Code, sub.Body.String())
		}
		if decodeData[AuditOrder](t, sub).ExtraCount != 1 {
			t.Fatalf("extra_count mismatch")
		}

		// 处理 extra 差异：correct_capacity 将 sh.used 修正为该货架实物盘点数（2）
		dr := listDiscrepanciesHTTP(t, h, a.ID, DiscPending, DiscExtra)
		cb := fmt.Sprintf(`{"action":"correct_capacity","target_shelf_id":%d}`, sh.ID)
		cr := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audit-discrepancies/%d/confirm", dr.ID), cb)
		if cr.Code != http.StatusOK {
			t.Fatalf("confirm correct_capacity status=%d body=%s", cr.Code, cr.Body.String())
		}

		// 断言 used 由 1 修正为实物盘点数 2
		got, _ := svc.GetShelf(ctx, sh.ID)
		if got.Used != 2 {
			t.Fatalf("shelf used=%d, want 2 (physical count)", got.Used)
		}
	})

	t.Run("mark_exception", func(t *testing.T) {
		svc, h := newTestAPI(t)
		ctx := context.Background()

		sh := &Shelf{Code: "ME-01", Capacity: 5, Enabled: true}
		if _, err := svc.CreateShelf(ctx, sh, "tester"); err != nil {
			t.Fatalf("create shelf: %v", err)
		}
		p := &Parcel{WaybillNo: "ME0001", ShelfID: &sh.ID, RecipientName: "异", RecipientPhone: "13800138000"}
		stored, err := svc.StoreParcel(ctx, p, "tester")
		if err != nil {
			t.Fatalf("store parcel: %v", err)
		}
		if stored.Status != StatusStored {
			t.Fatalf("parcel status=%s, want stored", stored.Status)
		}

		// 创建 all 盘点单，不登记 p 实物 → missing
		rec := doRequest(t, h, http.MethodPost, "/api/v1/audits", `{"scope":"all"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create audit status=%d body=%s", rec.Code, rec.Body.String())
		}
		a := decodeData[AuditOrder](t, rec)

		sub := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/submit", a.ID), "")
		if sub.Code != http.StatusOK {
			t.Fatalf("submit status=%d body=%s", sub.Code, sub.Body.String())
		}
		if decodeData[AuditOrder](t, sub).MissingCount != 1 {
			t.Fatalf("missing_count mismatch")
		}

		// 处理 missing 差异：mark_exception 将 stored 包裹标记为 stranded
		dr := listDiscrepanciesHTTP(t, h, a.ID, DiscPending, DiscMissing)
		cr := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audit-discrepancies/%d/confirm", dr.ID), `{"action":"mark_exception","reason":"实物缺失登记异常"}`)
		if cr.Code != http.StatusOK {
			t.Fatalf("confirm mark_exception status=%d body=%s", cr.Code, cr.Body.String())
		}

		// 断言包裹由 stored 变为 stranded
		got, err := svc.GetParcel(ctx, p.ID)
		if err != nil {
			t.Fatalf("get parcel: %v", err)
		}
		if got.Status != StatusStranded {
			t.Fatalf("parcel status=%s, want stranded", got.Status)
		}
	})
}

// TestAuditSubmittedConflictsAndStatsHTTP: 已 submitted 后再登记 actual 与重复 submit 均返回
// 冲突/非法流转；并校验 GET /api/v1/stats/audits 的 accuracy_rate 与 pending_discrepancies。
func TestAuditSubmittedConflictsAndStatsHTTP(t *testing.T) {
	svc, h := newTestAPI(t)
	ctx := context.Background()

	s1 := &Shelf{Code: "SC-01", Capacity: 5, Enabled: true}
	s2 := &Shelf{Code: "SC-02", Capacity: 5, Enabled: true}
	if _, err := svc.CreateShelf(ctx, s1, "tester"); err != nil {
		t.Fatalf("create s1: %v", err)
	}
	if _, err := svc.CreateShelf(ctx, s2, "tester"); err != nil {
		t.Fatalf("create s2: %v", err)
	}
	p1 := &Parcel{WaybillNo: "SC0001", ShelfID: &s1.ID, RecipientName: "甲", RecipientPhone: "13800138000"}
	p2 := &Parcel{WaybillNo: "SC0002", ShelfID: &s2.ID, RecipientName: "乙", RecipientPhone: "13800138001"}
	if _, err := svc.StoreParcel(ctx, p1, "tester"); err != nil {
		t.Fatalf("store p1: %v", err)
	}
	if _, err := svc.StoreParcel(ctx, p2, "tester"); err != nil {
		t.Fatalf("store p2: %v", err)
	}

	// 创建 all 盘点单
	rec := doRequest(t, h, http.MethodPost, "/api/v1/audits", `{"scope":"all"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create audit status=%d body=%s", rec.Code, rec.Body.String())
	}
	a := decodeData[AuditOrder](t, rec)

	// p1 登记在 s1（一致），p2 登记在 s1（系统在 s2 → shelf_mismatch）
	reg := func(waybill string, shelfID int64) {
		b := fmt.Sprintf(`{"waybill_no":%q,"actual_shelf_id":%d}`, waybill, shelfID)
		r := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/actual", a.ID), b)
		if r.Code != http.StatusOK {
			t.Fatalf("register actual %s status=%d body=%s", waybill, r.Code, r.Body.String())
		}
	}
	reg(p1.WaybillNo, s1.ID)
	reg(p2.WaybillNo, s1.ID)

	// 提交 → matched=1, mismatch=1
	sub := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/submit", a.ID), "")
	if sub.Code != http.StatusOK {
		t.Fatalf("submit status=%d body=%s", sub.Code, sub.Body.String())
	}
	submitted := decodeData[AuditOrder](t, sub)
	if submitted.Status != AuditSubmitted {
		t.Fatalf("status=%s, want submitted", submitted.Status)
	}
	if submitted.MatchedCount != 1 || submitted.MismatchCount != 1 {
		t.Fatalf("matched=%d mismatch=%d, want 1/1", submitted.MatchedCount, submitted.MismatchCount)
	}

	// 已 submitted：再登记 actual 应返回非法流转（HTTP 409）
	again := fmt.Sprintf(`{"waybill_no":%q,"actual_shelf_id":%d}`, p1.WaybillNo, s2.ID)
	ar := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/actual", a.ID), again)
	if ar.Code != http.StatusConflict {
		t.Fatalf("register actual after submit status=%d, want %d (body=%s)", ar.Code, http.StatusConflict, ar.Body.String())
	}
	if env := decodeEnvelope(t, ar); env.Code != CodeBadTransition {
		t.Fatalf("actual error code=%d, want %d", env.Code, CodeBadTransition)
	}

	// 已 submitted：重复 submit 应返回非法流转（HTTP 409）
	sub2 := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/submit", a.ID), "")
	if sub2.Code != http.StatusConflict {
		t.Fatalf("repeat submit status=%d, want %d (body=%s)", sub2.Code, http.StatusConflict, sub2.Body.String())
	}
	if env := decodeEnvelope(t, sub2); env.Code != CodeBadTransition {
		t.Fatalf("submit error code=%d, want %d", env.Code, CodeBadTransition)
	}

	// GET /api/v1/stats/audits：accuracy_rate=matched/total=1/2=0.5，pending_discrepancies=1
	sr := doRequest(t, h, http.MethodGet, "/api/v1/stats/audits", "")
	if sr.Code != http.StatusOK {
		t.Fatalf("stats audits status=%d body=%s", sr.Code, sr.Body.String())
	}
	stats := decodeData[AuditStats](t, sr)
	if stats.AccuracyRate != 0.5 {
		t.Fatalf("accuracy_rate=%v, want 0.5", stats.AccuracyRate)
	}
	if stats.PendingDiscrepancies != 1 {
		t.Fatalf("pending_discrepancies=%d, want 1", stats.PendingDiscrepancies)
	}
}

// TestAuditAllSingleLockConflictHTTP: all 盘点与覆盖其货架的 single 盘点双向冲突。
// audit_shelf_locks 的 shelf_id 唯一约束在 DB 级阻止同一货架被两张未结束盘点同时持有，
// 弥补 audit_orders 部分唯一索引无法阻止 all 与覆盖货架的 single 并存的缺陷。
func TestAuditAllSingleLockConflictHTTP(t *testing.T) {
	t.Run("all_then_single", func(t *testing.T) {
		svc, h := newTestAPI(t)
		ctx := context.Background()

		s1 := &Shelf{Code: "LK-01", Capacity: 5, Enabled: true}
		s2 := &Shelf{Code: "LK-02", Capacity: 5, Enabled: true}
		if _, err := svc.CreateShelf(ctx, s1, "tester"); err != nil {
			t.Fatalf("create s1: %v", err)
		}
		if _, err := svc.CreateShelf(ctx, s2, "tester"); err != nil {
			t.Fatalf("create s2: %v", err)
		}
		if _, err := svc.StoreParcel(ctx, &Parcel{WaybillNo: "LK0001", ShelfID: &s1.ID, RecipientName: "甲", RecipientPhone: "13800138000"}, "tester"); err != nil {
			t.Fatalf("store parcel: %v", err)
		}

		// 先建 all 盘点 → 锁定全部货架（含 s1、s2）
		rec := doRequest(t, h, http.MethodPost, "/api/v1/audits", `{"scope":"all"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create all audit status=%d body=%s", rec.Code, rec.Body.String())
		}

		// 再对覆盖货架 s1 建 single → 应冲突（DB 货架锁，服务层同范围检测无法发现 all）
		singleBody := fmt.Sprintf(`{"scope":"single","shelf_id":%d}`, s1.ID)
		rec2 := doRequest(t, h, http.MethodPost, "/api/v1/audits", singleBody)
		if rec2.Code != http.StatusConflict {
			t.Fatalf("single after all status=%d, want %d (body=%s)", rec2.Code, http.StatusConflict, rec2.Body.String())
		}
		if env := decodeEnvelope(t, rec2); env.Code != CodeConflict {
			t.Fatalf("single after all error code=%d, want %d", env.Code, CodeConflict)
		}
	})

	t.Run("single_then_all", func(t *testing.T) {
		svc, h := newTestAPI(t)
		ctx := context.Background()

		s1 := &Shelf{Code: "LK-11", Capacity: 5, Enabled: true}
		s2 := &Shelf{Code: "LK-12", Capacity: 5, Enabled: true}
		if _, err := svc.CreateShelf(ctx, s1, "tester"); err != nil {
			t.Fatalf("create s1: %v", err)
		}
		if _, err := svc.CreateShelf(ctx, s2, "tester"); err != nil {
			t.Fatalf("create s2: %v", err)
		}
		if _, err := svc.StoreParcel(ctx, &Parcel{WaybillNo: "LK0011", ShelfID: &s1.ID, RecipientName: "甲", RecipientPhone: "13800138000"}, "tester"); err != nil {
			t.Fatalf("store parcel: %v", err)
		}

		// 先对 s1 建 single 盘点 → 锁定 s1
		singleBody := fmt.Sprintf(`{"scope":"single","shelf_id":%d}`, s1.ID)
		rec := doRequest(t, h, http.MethodPost, "/api/v1/audits", singleBody)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create single audit status=%d body=%s", rec.Code, rec.Body.String())
		}

		// 再建 all 盘点（覆盖 s1）→ 应冲突（DB 货架锁）
		rec2 := doRequest(t, h, http.MethodPost, "/api/v1/audits", `{"scope":"all"}`)
		if rec2.Code != http.StatusConflict {
			t.Fatalf("all after single status=%d, want %d (body=%s)", rec2.Code, http.StatusConflict, rec2.Body.String())
		}
		if env := decodeEnvelope(t, rec2); env.Code != CodeConflict {
			t.Fatalf("all after single error code=%d, want %d", env.Code, CodeConflict)
		}
	})
}

// TestAuditZeroDiscrepancyAutoConfirmedHTTP: 提交盘点时差异数为 0，应直接 confirmed
// 并释放货架锁；之后可对同一货架创建新盘点单。
func TestAuditZeroDiscrepancyAutoConfirmedHTTP(t *testing.T) {
	svc, h := newTestAPI(t)
	ctx := context.Background()

	sh := &Shelf{Code: "ZD-01", Capacity: 5, Enabled: true}
	if _, err := svc.CreateShelf(ctx, sh, "tester"); err != nil {
		t.Fatalf("create shelf: %v", err)
	}
	p := &Parcel{WaybillNo: "ZD0001", ShelfID: &sh.ID, RecipientName: "零差异", RecipientPhone: "13800138000"}
	if _, err := svc.StoreParcel(ctx, p, "tester"); err != nil {
		t.Fatalf("store parcel: %v", err)
	}

	// 创建 single 盘点单
	body := fmt.Sprintf(`{"scope":"single","shelf_id":%d}`, sh.ID)
	rec := doRequest(t, h, http.MethodPost, "/api/v1/audits", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create audit status=%d body=%s", rec.Code, rec.Body.String())
	}
	a := decodeData[AuditOrder](t, rec)

	// 登记实物：p 在 sh，与系统一致 → match（零差异）
	regBody := fmt.Sprintf(`{"waybill_no":%q,"actual_shelf_id":%d}`, p.WaybillNo, sh.ID)
	ar := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/actual", a.ID), regBody)
	if ar.Code != http.StatusOK {
		t.Fatalf("register actual status=%d body=%s", ar.Code, ar.Body.String())
	}

	// 提交：差异数为 0 → 直接 confirmed（不再停留于 submitted）
	sub := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/submit", a.ID), "")
	if sub.Code != http.StatusOK {
		t.Fatalf("submit status=%d body=%s", sub.Code, sub.Body.String())
	}
	submitted := decodeData[AuditOrder](t, sub)
	if submitted.Status != AuditConfirmed {
		t.Fatalf("status=%s, want confirmed (zero discrepancy)", submitted.Status)
	}
	if submitted.PendingCount != 0 || submitted.MatchedCount != 1 {
		t.Fatalf("pending=%d matched=%d, want 0/1", submitted.PendingCount, submitted.MatchedCount)
	}

	// confirmed 后货架锁已释放：可对同一货架创建新盘点单
	rec2 := doRequest(t, h, http.MethodPost, "/api/v1/audits", body)
	if rec2.Code != http.StatusCreated {
		t.Fatalf("create new audit after confirm status=%d, want %d (body=%s)", rec2.Code, http.StatusCreated, rec2.Body.String())
	}
}

func TestAuditAllScopeUsesCreationSnapshotHTTP(t *testing.T) {
	svc, h := newTestAPI(t)
	ctx := context.Background()

	original := &Shelf{Code: "SS-01", Capacity: 5, Enabled: true}
	if _, err := svc.CreateShelf(ctx, original, "tester"); err != nil {
		t.Fatalf("create original shelf: %v", err)
	}
	rec := doRequest(t, h, http.MethodPost, "/api/v1/audits", `{"scope":"all"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create all audit status=%d body=%s", rec.Code, rec.Body.String())
	}
	audit := decodeData[AuditOrder](t, rec)

	added := &Shelf{Code: "SS-02", Capacity: 5, Enabled: true}
	if _, err := svc.CreateShelf(ctx, added, "tester"); err != nil {
		t.Fatalf("create post-snapshot shelf: %v", err)
	}

	registerAdded := fmt.Sprintf(`{"waybill_no":"SS0002","actual_shelf_id":%d}`, added.ID)
	actualRec := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/actual", audit.ID), registerAdded)
	if actualRec.Code != http.StatusBadRequest {
		t.Fatalf("register on post-snapshot shelf status=%d, want %d (body=%s)", actualRec.Code, http.StatusBadRequest, actualRec.Body.String())
	}
	if env := decodeEnvelope(t, actualRec); env.Code != CodeInvalidParam {
		t.Fatalf("register post-snapshot shelf code=%d, want %d", env.Code, CodeInvalidParam)
	}

	registerOriginal := fmt.Sprintf(`{"waybill_no":"SS0001","actual_shelf_id":%d}`, original.ID)
	if ar := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/actual", audit.ID), registerOriginal); ar.Code != http.StatusOK {
		t.Fatalf("register snapshot shelf status=%d body=%s", ar.Code, ar.Body.String())
	}
	if sub := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audits/%d/submit", audit.ID), ""); sub.Code != http.StatusOK {
		t.Fatalf("submit audit status=%d body=%s", sub.Code, sub.Body.String())
	}
	disc := listDiscrepanciesHTTP(t, h, audit.ID, DiscPending, DiscExtra)
	confirmBody := fmt.Sprintf(`{"action":"correct_capacity","target_shelf_id":%d}`, added.ID)
	confirmRec := doRequest(t, h, http.MethodPost, fmt.Sprintf("/api/v1/audit-discrepancies/%d/confirm", disc.ID), confirmBody)
	if confirmRec.Code != http.StatusBadRequest {
		t.Fatalf("correct post-snapshot shelf status=%d, want %d (body=%s)", confirmRec.Code, http.StatusBadRequest, confirmRec.Body.String())
	}
	if env := decodeEnvelope(t, confirmRec); env.Code != CodeInvalidParam {
		t.Fatalf("correct post-snapshot shelf code=%d, want %d", env.Code, CodeInvalidParam)
	}
	gotAdded, err := svc.GetShelf(ctx, added.ID)
	if err != nil || gotAdded.Used != 0 {
		t.Fatalf("post-snapshot shelf used=%d err=%v, want unchanged 0", gotAdded.Used, err)
	}

	// 新货架不在 all 盘点快照中，因此也不应被该盘点锁定。
	singleBody := fmt.Sprintf(`{"scope":"single","shelf_id":%d}`, added.ID)
	if singleRec := doRequest(t, h, http.MethodPost, "/api/v1/audits", singleBody); singleRec.Code != http.StatusCreated {
		t.Fatalf("create single audit for post-snapshot shelf status=%d body=%s", singleRec.Code, singleRec.Body.String())
	}
}

func TestMigrateBackfillsOpenAuditShelfLocks(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open initial store: %v", err)
	}
	svc := NewService(s)
	ctx := context.Background()

	s1 := &Shelf{Code: "MG-01", Capacity: 5, Enabled: true}
	s2 := &Shelf{Code: "MG-02", Capacity: 5, Enabled: true}
	if _, err := svc.CreateShelf(ctx, s1, "tester"); err != nil {
		t.Fatalf("create s1: %v", err)
	}
	if _, err := svc.CreateShelf(ctx, s2, "tester"); err != nil {
		t.Fatalf("create s2: %v", err)
	}
	allAudit, err := svc.CreateAuditOrder(ctx, &CreateAuditOrderRequest{Scope: AuditScopeAll}, "tester")
	if err != nil {
		t.Fatalf("create all audit: %v", err)
	}

	s3 := &Shelf{Code: "MG-03", Capacity: 5, Enabled: true}
	if _, err := svc.CreateShelf(ctx, s3, "tester"); err != nil {
		t.Fatalf("create s3: %v", err)
	}
	singleAudit, err := svc.CreateAuditOrder(ctx, &CreateAuditOrderRequest{Scope: AuditScopeSingle, ShelfID: s3.ID}, "tester")
	if err != nil {
		t.Fatalf("create single audit: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE audit_orders SET status='submitted' WHERE id=?`, singleAudit.ID); err != nil {
		t.Fatalf("mark legacy audit submitted: %v", err)
	}
	// 模拟旧版数据库：有未结束盘点，但还没有货架锁表。
	if _, err := s.db.ExecContext(ctx, `DROP TABLE audit_shelf_locks`); err != nil {
		t.Fatalf("drop legacy lock table: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close initial store: %v", err)
	}

	upgraded, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open upgraded store: %v", err)
	}
	t.Cleanup(func() { _ = upgraded.Close() })
	rows, err := upgraded.db.QueryContext(ctx, `SELECT audit_id,shelf_id FROM audit_shelf_locks ORDER BY shelf_id`)
	if err != nil {
		t.Fatalf("query backfilled locks: %v", err)
	}
	defer rows.Close()
	locks := make(map[int64]int64)
	for rows.Next() {
		var auditID, shelfID int64
		if err := rows.Scan(&auditID, &shelfID); err != nil {
			t.Fatalf("scan backfilled lock: %v", err)
		}
		locks[shelfID] = auditID
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate backfilled locks: %v", err)
	}
	want := map[int64]int64{s1.ID: allAudit.ID, s2.ID: allAudit.ID, s3.ID: singleAudit.ID}
	if len(locks) != len(want) {
		t.Fatalf("backfilled locks=%v, want %v", locks, want)
	}
	for shelfID, auditID := range want {
		if locks[shelfID] != auditID {
			t.Fatalf("lock for shelf %d=%d, want audit %d (all locks=%v)", shelfID, locks[shelfID], auditID, locks)
		}
	}
}
