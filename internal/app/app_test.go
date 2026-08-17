package app

import (
	"context"
	"path/filepath"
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
