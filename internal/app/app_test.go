package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestSeedCouriers(t *testing.T) {
	s := newTestStore(t)
	var n int64
	if err := s.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM courier_companies`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n < 8 {
		t.Fatalf("expected >=8 seeded couriers, got %d", n)
	}
	// 再调用一次应幂等
	if err := s.SeedCouriers(context.Background()); err != nil {
		t.Fatal(err)
	}
	var n2 int64
	_ = s.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM courier_companies`).Scan(&n2)
	if n2 != n {
		t.Fatalf("seed not idempotent: %d vs %d", n, n2)
	}
}

func TestStoreParcel_FullFlow(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	// 准备货架
	shelf := &Shelf{Code: "A-01", Name: "A区1号", Capacity: 2, Enabled: true}
	if _, err := svc.CreateShelf(ctx, shelf, "tester"); err != nil {
		t.Fatalf("create shelf: %v", err)
	}

	// 入库
	p := &Parcel{
		WaybillNo:      "SF1234567890",
		ShelfID:        &shelf.ID,
		RecipientName:  "张三",
		RecipientPhone: "13800138000",
	}
	stored, err := svc.StoreParcel(ctx, p, "tester")
	if err != nil {
		t.Fatalf("store parcel: %v", err)
	}
	if stored.PickupCode == "" || len(stored.PickupCode) != 6 {
		t.Fatalf("pickup code must be 6 digits, got %q", stored.PickupCode)
	}
	if stored.Status != StatusStored {
		t.Fatalf("status = %s, want stored", stored.Status)
	}
	// 货架已用 +1
	sh, _ := svc.GetShelf(ctx, shelf.ID)
	if sh.Used != 1 {
		t.Fatalf("shelf used = %d, want 1", sh.Used)
	}

	// 重复入库同运单号应失败
	_, err = svc.StoreParcel(ctx, &Parcel{
		WaybillNo:      "SF1234567890",
		ShelfID:        &shelf.ID,
		RecipientName:  "张三",
		RecipientPhone: "13800138000",
	}, "tester")
	if err == nil {
		t.Fatal("expected duplicate waybill error")
	}
	ae := asAppError(err)
	if ae.code != CodeConflict {
		t.Fatalf("duplicate waybill code = %d, want %d", ae.code, CodeConflict)
	}

	// 取件核销
	rec, err := svc.Pickup(ctx, stored.PickupCode, "T-001", "clerk")
	if err != nil {
		t.Fatalf("pickup: %v", err)
	}
	if rec.ParcelID != stored.ID {
		t.Fatalf("pickup record parcel = %d, want %d", rec.ParcelID, stored.ID)
	}
	// 已取件不能再次核销
	_, err = svc.Pickup(ctx, stored.PickupCode, "T-001", "clerk")
	if err == nil || asAppError(err).code != CodeAlreadyPicked {
		t.Fatalf("expected already-picked error, got %v", err)
	}
	// 货架容量释放
	sh, _ = svc.GetShelf(ctx, shelf.ID)
	if sh.Used != 0 {
		t.Fatalf("shelf used = %d, want 0 after pickup", sh.Used)
	}
	// 取件记录长期保留
	records, total, _ := svc.ListPickupRecords(ctx, stored.ID, 1, 10)
	if total != 1 || len(records) != 1 {
		t.Fatalf("pickup records = %d/%d, want 1", len(records), total)
	}
}

func TestShelfCapacityAndDisabled(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	shelf := &Shelf{Code: "B-01", Capacity: 1, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")

	p1 := &Parcel{WaybillNo: "WB0001", ShelfID: &shelf.ID, RecipientName: "李四", RecipientPhone: "13900139000"}
	if _, err := svc.StoreParcel(ctx, p1, "tester"); err != nil {
		t.Fatalf("store p1: %v", err)
	}
	// 容量已满
	_, err := svc.StoreParcel(ctx, &Parcel{WaybillNo: "WB0002", ShelfID: &shelf.ID, RecipientName: "王五", RecipientPhone: "13900139001"}, "tester")
	if err == nil || asAppError(err).code != CodeShelfFull {
		t.Fatalf("expected shelf full, got %v", err)
	}

	// 禁用货架
	shelf.Enabled = false
	svc.UpdateShelf(ctx, shelf, "tester")
	_, err = svc.StoreParcel(ctx, &Parcel{WaybillNo: "WB0003", ShelfID: &shelf.ID, RecipientName: "赵六", RecipientPhone: "13900139002"}, "tester")
	if err == nil || asAppError(err).code != CodeShelfDisabled {
		t.Fatalf("expected shelf disabled, got %v", err)
	}
}

func TestMoveParcel(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	src := &Shelf{Code: "C-01", Capacity: 5, Enabled: true}
	dst := &Shelf{Code: "C-02", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, src, "tester")
	svc.CreateShelf(ctx, dst, "tester")

	p := &Parcel{WaybillNo: "MV0001", ShelfID: &src.ID, RecipientName: "孙七", RecipientPhone: "13700137000"}
	stored, _ := svc.StoreParcel(ctx, p, "tester")

	_, err := svc.MoveParcel(ctx, stored.ID, dst.ID, "tester")
	if err != nil {
		t.Fatalf("move: %v", err)
	}
	srcSh, _ := svc.GetShelf(ctx, src.ID)
	dstSh, _ := svc.GetShelf(ctx, dst.ID)
	if srcSh.Used != 0 || dstSh.Used != 1 {
		t.Fatalf("after move src.used=%d dst.used=%d", srcSh.Used, dstSh.Used)
	}
	moved, _ := svc.GetParcel(ctx, stored.ID)
	if *moved.ShelfID != dst.ID {
		t.Fatalf("parcel shelf = %d, want %d", *moved.ShelfID, dst.ID)
	}
	// 目标货架容量不足时移架失败
	tiny := &Shelf{Code: "C-03", Capacity: 1, Enabled: true}
	svc.CreateShelf(ctx, tiny, "tester")
	svc.StoreParcel(ctx, &Parcel{WaybillNo: "MV0002", ShelfID: &tiny.ID, RecipientName: "周八", RecipientPhone: "13700137001"}, "tester")
	_, err = svc.MoveParcel(ctx, moved.ID, tiny.ID, "tester")
	if err == nil || asAppError(err).code != CodeShelfFull {
		t.Fatalf("expected target shelf full, got %v", err)
	}
}

func TestReturnParcel(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	shelf := &Shelf{Code: "D-01", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")
	p := &Parcel{WaybillNo: "RT0001", ShelfID: &shelf.ID, RecipientName: "吴九", RecipientPhone: "13600136000"}
	stored, _ := svc.StoreParcel(ctx, p, "tester")

	// 退回必须填写原因
	_, err := svc.ReturnParcel(ctx, stored.ID, "", "tester")
	if err == nil || asAppError(err).code != CodeInvalidParam {
		t.Fatalf("expected invalid param for empty reason, got %v", err)
	}
	_, err = svc.ReturnParcel(ctx, stored.ID, "收件人拒收", "tester")
	if err != nil {
		t.Fatalf("return: %v", err)
	}
	ret, _ := svc.GetParcel(ctx, stored.ID)
	if ret.Status != StatusReturned || ret.ReturnReason != "收件人拒收" {
		t.Fatalf("parcel status=%s reason=%q", ret.Status, ret.ReturnReason)
	}
	sh, _ := svc.GetShelf(ctx, shelf.ID)
	if sh.Used != 0 {
		t.Fatalf("shelf used=%d after return, want 0", sh.Used)
	}
	// 已退回不能再次退回
	_, err = svc.ReturnParcel(ctx, stored.ID, "again", "tester")
	if err == nil || asAppError(err).code != CodeBadTransition {
		t.Fatalf("expected bad transition, got %v", err)
	}
}

func TestStrandedAndStats(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	shelf := &Shelf{Code: "E-01", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")

	p := &Parcel{WaybillNo: "ST0001", ShelfID: &shelf.ID, RecipientName: "郑十", RecipientPhone: "13500135000"}
	stored, _ := svc.StoreParcel(ctx, p, "tester")

	// 标记滞留
	str, err := svc.MarkStranded(ctx, stored.ID, "超过三日未取", "tester")
	if err != nil {
		t.Fatalf("stranded: %v", err)
	}
	if str.Status != StatusStranded {
		t.Fatalf("status=%s, want stranded", str.Status)
	}
	// 已滞留不能再次标记（仅 stored 可标记）
	_, err = svc.MarkStranded(ctx, stored.ID, "again", "tester")
	if err == nil || asAppError(err).code != CodeBadTransition {
		t.Fatalf("expected bad transition, got %v", err)
	}

	// 手动插入一条 4 天前的待取件包裹，验证超期统计
	old := time.Now().UTC().Add(-4 * 24 * time.Hour).Format(time.RFC3339)
	_, _ = s.db.ExecContext(ctx,
		`INSERT INTO parcels(waybill_no,shelf_id,recipient_name,recipient_phone,pickup_code,status,stored_at,archived,created_at,updated_at)
		 VALUES('OLD0001',?,?,'13500135001','999999','stored',?,0,?,?)`,
		shelf.ID, "陈旧", old, old, old)

	stats, err := svc.StatsOverview(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.TodayStored != 1 {
		t.Fatalf("today_stored=%d, want 1", stats.TodayStored)
	}
	if stats.Stranded != 1 {
		t.Fatalf("stranded=%d, want 1", stats.Stranded)
	}
	if stats.OverdueNotPicked != 1 {
		t.Fatalf("overdue_not_picked=%d, want 1", stats.OverdueNotPicked)
	}
	if len(stats.CourierCounts) < 8 {
		t.Fatalf("courier_counts=%d, want >=8", len(stats.CourierCounts))
	}
}

func TestListParcelsFilters(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	couriers, _, _ := svc.ListCouriers(ctx, 1, 50, false)
	if len(couriers) == 0 {
		t.Fatal("no couriers seeded")
	}
	shelf := &Shelf{Code: "F-01", Capacity: 10, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")

	p := &Parcel{
		WaybillNo: "SF8888", ShelfID: &shelf.ID, CourierID: &couriers[0].ID,
		RecipientName: "测试", RecipientPhone: "13800138000",
	}
	if _, err := svc.StoreParcel(ctx, p, "tester"); err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC().Format("2006-01-02")
	cases := []struct {
		name string
		f    parcelFilter
	}{
		{"waybill", parcelFilter{WaybillNo: "SF8888"}},
		{"phone_last4", parcelFilter{PhoneLast4: "8000"}},
		{"status", parcelFilter{Status: StatusStored}},
		{"courier", parcelFilter{CourierID: couriers[0].ID}},
		{"shelf", parcelFilter{ShelfID: shelf.ID}},
		{"stored_date", parcelFilter{StoredDate: today}},
	}
	for _, c := range cases {
		list, total, err := svc.ListParcels(ctx, c.f, 1, 10)
		if err != nil || total != 1 || len(list) != 1 {
			t.Fatalf("%s filter: list=%d total=%d err=%v", c.name, len(list), total, err)
		}
	}
}

func TestValidation(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	// 手机号格式校验
	_, err := svc.CreateResident(ctx, &Resident{Name: "A", Phone: "12345"}, "tester")
	if err == nil || asAppError(err).code != CodeInvalidParam {
		t.Fatalf("expected invalid phone, got %v", err)
	}
	// 运单号格式校验
	shelf := &Shelf{Code: "G-01", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")
	_, err = svc.StoreParcel(ctx, &Parcel{WaybillNo: "!!!", ShelfID: &shelf.ID, RecipientName: "A", RecipientPhone: "13800138000"}, "tester")
	if err == nil || asAppError(err).code != CodeInvalidParam {
		t.Fatalf("expected invalid waybill, got %v", err)
	}
}

func TestArchiveShelfWithParcels(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	shelf := &Shelf{Code: "H-01", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")
	svc.StoreParcel(ctx, &Parcel{WaybillNo: "AR0001", ShelfID: &shelf.ID, RecipientName: "A", RecipientPhone: "13800138000"}, "tester")

	// 仍有占用时归档应失败
	err := svc.ArchiveShelf(ctx, shelf.ID, "tester")
	if err == nil || asAppError(err).code != CodeConflict {
		t.Fatalf("expected conflict archiving occupied shelf, got %v", err)
	}
}

func TestAuditLog(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	shelf := &Shelf{Code: "I-01", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")
	p := &Parcel{WaybillNo: "AU0001", ShelfID: &shelf.ID, RecipientName: "A", RecipientPhone: "13800138000"}
	stored, _ := svc.StoreParcel(ctx, p, "auditor")
	svc.Pickup(ctx, stored.PickupCode, "T-1", "auditor")

	_, total, _ := svc.ListLogs(ctx, "parcel", stored.ID, 1, 50)
	if total < 2 {
		t.Fatalf("expected >=2 audit logs for parcel, got %d", total)
	}
}

func TestResidentCRUD(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	r := &Resident{Name: "测试住户", Phone: "13800138000", Room: "101"}
	created, err := svc.CreateResident(ctx, r, "tester")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, _ := svc.GetResident(ctx, created.ID)
	if got.Name != "测试住户" {
		t.Fatalf("got name %q", got.Name)
	}
	created.Room = "102"
	updated, _ := svc.UpdateResident(ctx, created, "tester")
	if updated.Room != "102" {
		t.Fatalf("room not updated: %q", updated.Room)
	}
	if err := svc.ArchiveResident(ctx, created.ID, "tester"); err != nil {
		t.Fatalf("archive: %v", err)
	}
	list, total, _ := svc.ListResidents(ctx, 1, 10)
	if total != 0 {
		t.Fatalf("after archive total=%d, want 0", total)
	}
	_ = list
}

// =============================================================================
// 通知管理测试
// =============================================================================

// TestSeedNotifyTemplates 验证默认通知模板已写入且幂等
func TestSeedNotifyTemplates(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	var n int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notify_templates`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n < 2 {
		t.Fatalf("expected >=2 seeded notify templates, got %d", n)
	}
	if err := s.SeedNotifyTemplates(ctx); err != nil {
		t.Fatal(err)
	}
	var n2 int64
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notify_templates`).Scan(&n2)
	if n2 != n {
		t.Fatalf("seed not idempotent: %d vs %d", n, n2)
	}
}

// TestNotifyTemplateCRUD 通知模板维护
func TestNotifyTemplateCRUD(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	tmpl := &NotifyTemplate{Code: "SMS_TEST", Name: "测试模板", Type: NotifyTypeFirst, Channel: NotifyChannelSMS, Title: "T", Content: "内容 {{waybill_no}}", Enabled: true}
	created, err := svc.CreateNotifyTemplate(ctx, tmpl, "tester")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !created.Enabled {
		t.Fatalf("template should default enabled")
	}
	// code 唯一冲突
	_, err = svc.CreateNotifyTemplate(ctx, &NotifyTemplate{Code: "SMS_TEST", Name: "x", Type: NotifyTypeFirst, Content: "y"}, "tester")
	if err == nil || asAppError(err).code != CodeConflict {
		t.Fatalf("expected conflict on dup code, got %v", err)
	}
	// 参数校验：type 非法
	_, err = svc.CreateNotifyTemplate(ctx, &NotifyTemplate{Code: "BAD", Name: "x", Type: "weird", Content: "y"}, "tester")
	if err == nil || asAppError(err).code != CodeInvalidParam {
		t.Fatalf("expected invalid type, got %v", err)
	}
	// 详情
	got, _ := svc.GetNotifyTemplate(ctx, created.ID)
	if got.Code != "SMS_TEST" {
		t.Fatalf("got code %q", got.Code)
	}
	// 修改
	created.Name = "改名"
	created.Content = "新内容"
	upd, _ := svc.UpdateNotifyTemplate(ctx, created, "tester")
	if upd.Name != "改名" {
		t.Fatalf("name not updated: %q", upd.Name)
	}
	// 列表按 type 筛选
	list, total, _ := svc.ListNotifyTemplates(ctx, NotifyTypeFirst, 1, 50)
	if total == 0 || len(list) == 0 {
		t.Fatalf("expected first templates, got %d/%d", len(list), total)
	}
	// 软归档
	if err := svc.ArchiveNotifyTemplate(ctx, created.ID, "tester"); err != nil {
		t.Fatalf("archive: %v", err)
	}
	// 再归档应返回 not found（已归档，archived=0 命中行数为 0）
	err = svc.ArchiveNotifyTemplate(ctx, created.ID, "tester")
	if err == nil || asAppError(err).code != CodeNotFound {
		t.Fatalf("expected not found on re-archive, got %v", err)
	}
}

// TestAutoFirstNotifyOnStore 入库自动生成首次通知任务
func TestAutoFirstNotifyOnStore(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	shelf := &Shelf{Code: "N-01", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")
	p := &Parcel{WaybillNo: "NF0001", ShelfID: &shelf.ID, RecipientName: "测试", RecipientPhone: "13800138000"}
	stored, err := svc.StoreParcel(ctx, p, "tester")
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	// 应有一条首次通知任务
	list, total, err := svc.ListNotifyTasks(ctx, notifyTaskFilter{ParcelID: stored.ID}, 1, 50)
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if total != 1 || len(list) != 1 {
		t.Fatalf("expected 1 notify task, got %d/%d", len(list), total)
	}
	tk := list[0]
	if tk.Type != NotifyTypeFirst {
		t.Fatalf("type=%s, want first", tk.Type)
	}
	if tk.Status != NotifyStatusPending {
		t.Fatalf("status=%s, want pending", tk.Status)
	}
	if !strings.Contains(tk.Content, "NF0001") {
		t.Fatalf("content not rendered: %q", tk.Content)
	}
	// 普通查询脱敏手机号
	if !strings.Contains(tk.RecipientPhone, "****") {
		t.Fatalf("phone not masked: %q", tk.RecipientPhone)
	}
	// 审计日志写入
	_, logTotal, _ := svc.ListLogs(ctx, "notify_task", tk.ID, 1, 50)
	if logTotal < 1 {
		t.Fatalf("expected >=1 audit log for notify_task, got %d", logTotal)
	}
}

// TestNotifyTaskDailyUniqueness 同一包裹同一类型一天只能生成一次
func TestNotifyTaskDailyUniqueness(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	shelf := &Shelf{Code: "N-02", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")
	p := &Parcel{WaybillNo: "NF0002", ShelfID: &shelf.ID, RecipientName: "测试", RecipientPhone: "13800138000"}
	stored, _ := svc.StoreParcel(ctx, p, "tester")

	// 直接再插入一条当日同类型任务，应触发 UNIQUE 约束
	tmpl, _ := getEnabledNotifyTemplateByType(ctx, s.db, NotifyTypeFirst)
	in := notifyTaskInput{
		parcelID: stored.ID, templateID: tmpl.ID, typ: NotifyTypeFirst, channel: tmpl.Channel,
		title: tmpl.Title, content: "dup", waybillNo: stored.WaybillNo,
		recipientName: stored.RecipientName, recipientPhone: stored.RecipientPhone,
	}
	_, err := insertNotifyTask(ctx, s.db, in)
	if err == nil || !errIsUniqueViolation(err) {
		t.Fatalf("expected unique violation, got %v", err)
	}
	// 仍只有一条
	_, total, _ := svc.ListNotifyTasks(ctx, notifyTaskFilter{ParcelID: stored.ID}, 1, 50)
	if total != 1 {
		t.Fatalf("expected 1 task after dup insert, got %d", total)
	}
}

// TestResendNotifyTaskStatusCheck 补发前校验包裹状态：已取件/已退回不得补发
func TestResendNotifyTaskStatusCheck(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	shelf := &Shelf{Code: "N-03", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")
	p := &Parcel{WaybillNo: "NF0003", ShelfID: &shelf.ID, RecipientName: "测试", RecipientPhone: "13800138000"}
	stored, _ := svc.StoreParcel(ctx, p, "tester")

	tasks, _, _ := svc.ListNotifyTasks(ctx, notifyTaskFilter{ParcelID: stored.ID}, 1, 50)
	taskID := tasks[0].ID

	// 取件后补发应失败（已取件不得继续通知）
	svc.Pickup(ctx, stored.PickupCode, "T-1", "clerk")
	_, err := svc.ResendNotifyTask(ctx, taskID, "tester")
	if err == nil || asAppError(err).code != CodeBadTransition {
		t.Fatalf("expected bad transition for picked parcel, got %v", err)
	}

	// 另起一个退回包裹
	shelf2 := &Shelf{Code: "N-04", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, shelf2, "tester")
	p2 := &Parcel{WaybillNo: "NF0004", ShelfID: &shelf2.ID, RecipientName: "测试", RecipientPhone: "13800138000"}
	stored2, _ := svc.StoreParcel(ctx, p2, "tester")
	tasks2, _, _ := svc.ListNotifyTasks(ctx, notifyTaskFilter{ParcelID: stored2.ID}, 1, 50)
	svc.ReturnParcel(ctx, stored2.ID, "收件人拒收", "tester")
	_, err = svc.ResendNotifyTask(ctx, tasks2[0].ID, "tester")
	if err == nil || asAppError(err).code != CodeBadTransition {
		t.Fatalf("expected bad transition for returned parcel, got %v", err)
	}
}

// TestResendNotifyTaskSuccess 待取/滞留包裹可补发，重置为 pending
func TestResendNotifyTaskSuccess(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	shelf := &Shelf{Code: "N-05", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")
	p := &Parcel{WaybillNo: "NF0005", ShelfID: &shelf.ID, RecipientName: "测试", RecipientPhone: "13800138000"}
	stored, _ := svc.StoreParcel(ctx, p, "tester")

	tasks, _, _ := svc.ListNotifyTasks(ctx, notifyTaskFilter{ParcelID: stored.ID}, 1, 50)
	taskID := tasks[0].ID
	// 先登记一次失败
	svc.RegisterNotifyResult(ctx, taskID, NotifyStatusFailed, "运营商限流", "sender")
	// 滞留后仍可补发
	svc.MarkStranded(ctx, stored.ID, "超时", "tester")
	out, err := svc.ResendNotifyTask(ctx, taskID, "tester")
	if err != nil {
		t.Fatalf("resend: %v", err)
	}
	if out.Status != NotifyStatusPending {
		t.Fatalf("status=%s, want pending after resend", out.Status)
	}
	if out.FailReason != "" {
		t.Fatalf("fail_reason should be cleared, got %q", out.FailReason)
	}
	// 补发审计日志
	_, logTotal, _ := svc.ListLogs(ctx, "notify_task", taskID, 1, 50)
	if logTotal < 2 {
		t.Fatalf("expected >=2 audit logs (create+resend), got %d", logTotal)
	}
}

// TestRegisterNotifyResult 发送结果登记：失败记录原因与重试次数
func TestRegisterNotifyResult(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	shelf := &Shelf{Code: "N-06", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")
	p := &Parcel{WaybillNo: "NF0006", ShelfID: &shelf.ID, RecipientName: "测试", RecipientPhone: "13800138000"}
	stored, _ := svc.StoreParcel(ctx, p, "tester")

	tasks, _, _ := svc.ListNotifyTasks(ctx, notifyTaskFilter{ParcelID: stored.ID}, 1, 50)
	taskID := tasks[0].ID

	// 失败登记必须填写原因
	_, err := svc.RegisterNotifyResult(ctx, taskID, NotifyStatusFailed, "", "sender")
	if err == nil || asAppError(err).code != CodeInvalidParam {
		t.Fatalf("expected invalid param for empty reason, got %v", err)
	}
	// 状态非法
	_, err = svc.RegisterNotifyResult(ctx, taskID, "weird", "", "sender")
	if err == nil || asAppError(err).code != CodeInvalidParam {
		t.Fatalf("expected invalid status, got %v", err)
	}
	// pending 不可登记
	_, err = svc.RegisterNotifyResult(ctx, taskID, NotifyStatusPending, "", "sender")
	if err == nil || asAppError(err).code != CodeInvalidParam {
		t.Fatalf("expected invalid (pending), got %v", err)
	}

	// 第一次失败
	out, err := svc.RegisterNotifyResult(ctx, taskID, NotifyStatusFailed, "运营商限流", "sender")
	if err != nil {
		t.Fatalf("register failed result: %v", err)
	}
	if out.Status != NotifyStatusFailed || out.FailReason != "运营商限流" || out.RetryCount != 1 {
		t.Fatalf("got status=%s reason=%q retry=%d", out.Status, out.FailReason, out.RetryCount)
	}
	// 补发重置后再失败，retry_count=2
	svc.ResendNotifyTask(ctx, taskID, "tester")
	out, _ = svc.RegisterNotifyResult(ctx, taskID, NotifyStatusFailed, "再次限流", "sender")
	if out.RetryCount != 2 {
		t.Fatalf("retry_count=%d, want 2", out.RetryCount)
	}
	// 发送记录应有三条，手机号脱敏
	records, recTotal, _ := svc.ListNotifySendRecords(ctx, taskID, 0, 1, 50)
	if recTotal != 2 {
		t.Fatalf("send records=%d, want 2", recTotal)
	}
	for _, r := range records {
		if !strings.Contains(r.Phone, "****") {
			t.Fatalf("send record phone not masked: %q", r.Phone)
		}
	}
}

// TestGenerateReminders 超时未取生成提醒任务，且每日唯一
func TestGenerateReminders(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	shelf := &Shelf{Code: "N-07", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")
	p := &Parcel{WaybillNo: "NF0007", ShelfID: &shelf.ID, RecipientName: "测试", RecipientPhone: "13800138000"}
	stored, _ := svc.StoreParcel(ctx, p, "tester")

	// 入库时间为 4 天前，满足 72 小时超时
	old := time.Now().UTC().Add(-4 * 24 * time.Hour).Format(time.RFC3339)
	_, _ = s.db.ExecContext(ctx,
		`UPDATE parcels SET stored_at=? WHERE id=?`, old, stored.ID)

	// 生成提醒
	n, err := svc.GenerateReminders(ctx, 72, "cron")
	if err != nil {
		t.Fatalf("generate reminders: %v", err)
	}
	if n != 1 {
		t.Fatalf("generated=%d, want 1", n)
	}
	// 应有一条 reminder 任务
	tasks, total, _ := svc.ListNotifyTasks(ctx, notifyTaskFilter{ParcelID: stored.ID, Type: NotifyTypeReminder}, 1, 50)
	if total != 1 || len(tasks) != 1 {
		t.Fatalf("expected 1 reminder task, got %d/%d", len(tasks), total)
	}
	// 再次生成应被每日唯一约束跳过
	n2, _ := svc.GenerateReminders(ctx, 72, "cron")
	if n2 != 0 {
		t.Fatalf("second generate=%d, want 0 (daily unique)", n2)
	}
}

// TestNotifyStats 通知统计
func TestNotifyStats(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	shelf := &Shelf{Code: "N-08", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")
	p := &Parcel{WaybillNo: "NF0008", ShelfID: &shelf.ID, RecipientName: "测试", RecipientPhone: "13800138000"}
	stored, _ := svc.StoreParcel(ctx, p, "tester")

	tasks, _, _ := svc.ListNotifyTasks(ctx, notifyTaskFilter{ParcelID: stored.ID}, 1, 50)
	taskID := tasks[0].ID
	// 登记一次成功
	svc.RegisterNotifyResult(ctx, taskID, NotifyStatusSuccess, "", "sender")
	// 取件
	svc.Pickup(ctx, stored.PickupCode, "T-1", "clerk")

	stats, err := svc.NotifyStats(ctx)
	if err != nil {
		t.Fatalf("notify stats: %v", err)
	}
	if stats.TodaySent != 1 {
		t.Fatalf("today_sent=%d, want 1", stats.TodaySent)
	}
	if stats.TodayFailed != 0 {
		t.Fatalf("today_failed=%d, want 0", stats.TodayFailed)
	}
	if stats.NotifiedTotal != 1 {
		t.Fatalf("notified_total=%d, want 1", stats.NotifiedTotal)
	}
	if stats.NotifiedPicked != 1 {
		t.Fatalf("notified_picked=%d, want 1", stats.NotifiedPicked)
	}
	if stats.NotifyPickupRate != 1.0 {
		t.Fatalf("notify_pickup_rate=%v, want 1.0", stats.NotifyPickupRate)
	}
}

// setupReminderCandidate 准备一个已入库的包裹并返回其提醒候选与启用模板。
func setupReminderCandidate(t *testing.T, svc *Service, s *Store, ctx context.Context, waybill string) (reminderCandidate, *NotifyTemplate) {
	t.Helper()
	shelf := &Shelf{Code: "N-09", Capacity: 5, Enabled: true}
	if _, err := svc.CreateShelf(ctx, shelf, "tester"); err != nil {
		t.Fatalf("create shelf: %v", err)
	}
	p := &Parcel{WaybillNo: waybill, ShelfID: &shelf.ID, RecipientName: "测试", RecipientPhone: "13800138000"}
	stored, err := svc.StoreParcel(ctx, p, "tester")
	if err != nil {
		t.Fatalf("store parcel: %v", err)
	}
	tmpl, err := getEnabledNotifyTemplateByType(ctx, s.db, NotifyTypeReminder)
	if err != nil {
		t.Fatalf("get reminder template: %v", err)
	}
	c := reminderCandidate{
		ID: stored.ID, WaybillNo: stored.WaybillNo,
		RecipientName: stored.RecipientName, RecipientPhone: stored.RecipientPhone,
	}
	return c, tmpl
}

// TestGenerateReminderForCandidate_PickedSkipped 模拟并发：候选在 list 时为 stored，
// 但写入前包裹被取件核销。事务内重新校验状态后应跳过，不生成提醒任务。
func TestGenerateReminderForCandidate_PickedSkipped(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	c, tmpl := setupReminderCandidate(t, svc, s, ctx, "RG0001")

	// 候选确定后、生成提醒前，包裹被取件核销
	if _, err := svc.Pickup(ctx, getPickupCode(t, svc, c.ID), "T-1", "clerk"); err != nil {
		t.Fatalf("pickup: %v", err)
	}

	ok, err := svc.generateReminderForCandidate(ctx, c, tmpl, "cron")
	if err != nil {
		t.Fatalf("generate for picked parcel: unexpected err %v", err)
	}
	if ok {
		t.Fatal("expected no task created for picked parcel, got ok=true")
	}
	if _, total, _ := svc.ListNotifyTasks(ctx, notifyTaskFilter{ParcelID: c.ID, Type: NotifyTypeReminder}, 1, 50); total != 0 {
		t.Fatalf("expected 0 reminder task for picked parcel, got %d", total)
	}
}

// TestGenerateReminderForCandidate_ReturnedSkipped 模拟并发：写入前包裹被退回。
func TestGenerateReminderForCandidate_ReturnedSkipped(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	c, tmpl := setupReminderCandidate(t, svc, s, ctx, "RG0002")

	// 候选确定后、生成提醒前，包裹被退回
	if _, err := svc.ReturnParcel(ctx, c.ID, "收件人拒收", "tester"); err != nil {
		t.Fatalf("return: %v", err)
	}

	ok, err := svc.generateReminderForCandidate(ctx, c, tmpl, "cron")
	if err != nil {
		t.Fatalf("generate for returned parcel: unexpected err %v", err)
	}
	if ok {
		t.Fatal("expected no task created for returned parcel, got ok=true")
	}
	if _, total, _ := svc.ListNotifyTasks(ctx, notifyTaskFilter{ParcelID: c.ID, Type: NotifyTypeReminder}, 1, 50); total != 0 {
		t.Fatalf("expected 0 reminder task for returned parcel, got %d", total)
	}
}

// TestGenerateReminderForCandidate_SurfacesWriteError 非「每日唯一」冲突的写入异常
// 必须以错误返回，而不是被静默忽略。
func TestGenerateReminderForCandidate_SurfacesWriteError(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	c, tmpl := setupReminderCandidate(t, svc, s, ctx, "RG0003")

	// 安装触发器，使 notify_tasks 的 INSERT 一律失败（非唯一冲突错误）
	if _, err := s.db.ExecContext(ctx,
		`CREATE TRIGGER trg_fail_notify_insert BEFORE INSERT ON notify_tasks `+
			`BEGIN SELECT RAISE(ABORT, 'forced insert failure'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	ok, err := svc.generateReminderForCandidate(ctx, c, tmpl, "cron")
	if err == nil {
		t.Fatal("expected error from failed insert, got nil")
	}
	if ok {
		t.Fatal("expected ok=false on failed insert")
	}
	if errIsUniqueViolation(err) {
		t.Fatalf("error should not be a unique violation: %v", err)
	}
	if !strings.Contains(err.Error(), "forced insert failure") {
		t.Fatalf("error should surface trigger reason, got: %v", err)
	}
}

// TestGenerateReminderForCandidate_Success 正常生成提醒任务，并校验审计 target_id 为任务 ID。
func TestGenerateReminderForCandidate_Success(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	c, tmpl := setupReminderCandidate(t, svc, s, ctx, "RG0004")

	ok, err := svc.generateReminderForCandidate(ctx, c, tmpl, "cron")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if !ok {
		t.Fatal("expected task created, got ok=false")
	}
	tasks, total, err := svc.ListNotifyTasks(ctx, notifyTaskFilter{ParcelID: c.ID, Type: NotifyTypeReminder}, 1, 50)
	if err != nil || total != 1 || len(tasks) != 1 {
		t.Fatalf("expected 1 reminder task, got %d/%d err=%v", len(tasks), total, err)
	}
	// 审计日志 target_id 应为任务 ID（而非包裹 ID）
	_, logTotal, _ := svc.ListLogs(ctx, "notify_task", tasks[0].ID, 1, 50)
	if logTotal < 1 {
		t.Fatalf("expected >=1 audit log for notify_task %d, got %d", tasks[0].ID, logTotal)
	}
}

// TestGenerateReminders_SurfacesWriteError 批量生成过程中，非每日唯一冲突的写入异常
// 必须以错误返回给调用方，而非返回正常结果。
func TestGenerateReminders_SurfacesWriteError(t *testing.T) {
	s := newTestStore(t)
	svc := NewService(s)
	ctx := context.Background()

	shelf := &Shelf{Code: "N-10", Capacity: 5, Enabled: true}
	svc.CreateShelf(ctx, shelf, "tester")
	p := &Parcel{WaybillNo: "RG0005", ShelfID: &shelf.ID, RecipientName: "测试", RecipientPhone: "13800138000"}
	stored, _ := svc.StoreParcel(ctx, p, "tester")
	// 满足 72 小时超时，使其成为提醒候选
	old := time.Now().UTC().Add(-4 * 24 * time.Hour).Format(time.RFC3339)
	_, _ = s.db.ExecContext(ctx, `UPDATE parcels SET stored_at=? WHERE id=?`, old, stored.ID)

	// 安装触发器，使 INSERT 失败（候选 list 的 NOT EXISTS 仅 SELECT，不触发）
	if _, err := s.db.ExecContext(ctx,
		`CREATE TRIGGER trg_fail_notify_insert2 BEFORE INSERT ON notify_tasks `+
			`BEGIN SELECT RAISE(ABORT, 'forced insert failure'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	n, err := svc.GenerateReminders(ctx, 72, "cron")
	if err == nil {
		t.Fatal("expected error from failed batch insert, got nil")
	}
	if n != 0 {
		t.Fatalf("expected generated=0 on insert failure, got %d", n)
	}
	if errIsUniqueViolation(err) {
		t.Fatalf("error should not be a unique violation: %v", err)
	}
}

// getPickupCode 取包裹取件码
func getPickupCode(t *testing.T, svc *Service, id int64) string {
	t.Helper()
	p, err := svc.GetParcel(context.Background(), id)
	if err != nil {
		t.Fatalf("get parcel %d: %v", id, err)
	}
	return p.PickupCode
}
