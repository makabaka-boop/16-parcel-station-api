package app

import (
	"context"
	"fmt"
	"net/http"
)

// StatsOverview 统计概览
type StatsOverview struct {
	TodayStored      int64          `json:"today_stored"`       // 今日入库
	PendingPickup    int64          `json:"pending_pickup"`     // 待取件
	OverdueNotPicked int64          `json:"overdue_not_picked"` // 超过三日未取
	Stranded         int64          `json:"stranded"`           // 滞留
	PickedToday      int64          `json:"picked_today"`       // 今日已取
	ReturnedTotal    int64          `json:"returned_total"`     // 累计退回
	CourierCounts    []CourierCount `json:"courier_counts"`     // 各快递公司包裹数量
}

// CourierCount 快递公司包裹数量
type CourierCount struct {
	CourierID   int64  `json:"courier_id"`
	CourierName string `json:"courier_name"`
	Count       int64  `json:"count"`
}

func (svc *Service) StatsOverview(ctx context.Context) (*StatsOverview, error) {
	s := &StatsOverview{}
	queries := []struct {
		dst *int64
		sql string
	}{
		{&s.TodayStored, `SELECT COUNT(*) FROM parcels WHERE archived=0 AND date(stored_at)=date('now')`},
		{&s.PendingPickup, `SELECT COUNT(*) FROM parcels WHERE archived=0 AND status='stored'`},
		{&s.OverdueNotPicked, `SELECT COUNT(*) FROM parcels WHERE archived=0 AND status='stored' AND stored_at < datetime('now','-3 days')`},
		{&s.Stranded, `SELECT COUNT(*) FROM parcels WHERE archived=0 AND status='stranded'`},
		{&s.PickedToday, `SELECT COUNT(*) FROM parcels WHERE archived=0 AND status='picked' AND date(picked_at)=date('now')`},
		{&s.ReturnedTotal, `SELECT COUNT(*) FROM parcels WHERE archived=0 AND status='returned'`},
	}
	for _, q := range queries {
		if err := svc.store.db.QueryRowContext(ctx, q.sql).Scan(q.dst); err != nil {
			return nil, fmt.Errorf("stats: %w", err)
		}
	}
	rows, err := svc.store.db.QueryContext(ctx,
		`SELECT c.id, c.name, COUNT(p.id) FROM courier_companies c
		 LEFT JOIN parcels p ON p.courier_id=c.id AND p.archived=0
		 WHERE c.archived=0 GROUP BY c.id ORDER BY COUNT(p.id) DESC, c.id ASC`)
	if err != nil {
		return nil, fmt.Errorf("stats couriers: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var cc CourierCount
		if err := rows.Scan(&cc.CourierID, &cc.CourierName, &cc.Count); err != nil {
			return nil, err
		}
		s.CourierCounts = append(s.CourierCounts, cc)
	}
	return s, rows.Err()
}

func (a *API) StatsOverview(w http.ResponseWriter, r *http.Request) {
	out, err := a.svc.StatsOverview(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeOK(w, out)
}

func (a *API) ListLogs(w http.ResponseWriter, r *http.Request) {
	page, size := parsePage(r)
	q := r.URL.Query()
	targetType := q.Get("target_type")
	var targetID int64
	if v := q.Get("target_id"); v != "" {
		targetID, _ = parseInt64(v)
	}
	list, total, err := a.svc.ListLogs(r.Context(), targetType, targetID, page, size)
	if err != nil {
		writeError(w, err)
		return
	}
	writePage(w, list, total, page, size)
}

func parseInt64(s string) (int64, error) {
	var n int64
	_, err := fmt.Sscanf(s, "%d", &n)
	return n, err
}
