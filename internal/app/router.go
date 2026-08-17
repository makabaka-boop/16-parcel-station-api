package app

import (
	"log/slog"
	"net"
	"net/http"
	"time"
)

// NewRouter 注册所有路由并附加日志中间件
func NewRouter(api *API, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()

	// health check
	mux.HandleFunc("GET /health", api.Health)

	// stats & logs
	mux.HandleFunc("GET /api/v1/stats/overview", api.StatsOverview)
	mux.HandleFunc("GET /api/v1/stats/audits", api.StatsAudits)
	mux.HandleFunc("GET /api/v1/logs", api.ListLogs)

	// pickup
	mux.HandleFunc("POST /api/v1/pickup", api.Pickup)
	mux.HandleFunc("GET /api/v1/pickup/records", api.ListPickupRecords)

	// residents
	mux.HandleFunc("POST /api/v1/residents", api.CreateResident)
	mux.HandleFunc("GET /api/v1/residents", api.ListResidents)
	mux.HandleFunc("GET /api/v1/residents/{id}", api.GetResident)
	mux.HandleFunc("PUT /api/v1/residents/{id}", api.UpdateResident)
	mux.HandleFunc("DELETE /api/v1/residents/{id}", api.ArchiveResident)

	// couriers
	mux.HandleFunc("POST /api/v1/couriers", api.CreateCourier)
	mux.HandleFunc("GET /api/v1/couriers", api.ListCouriers)
	mux.HandleFunc("GET /api/v1/couriers/{id}", api.GetCourier)
	mux.HandleFunc("PUT /api/v1/couriers/{id}", api.UpdateCourier)
	mux.HandleFunc("DELETE /api/v1/couriers/{id}", api.ArchiveCourier)

	// shelves
	mux.HandleFunc("POST /api/v1/shelves", api.CreateShelf)
	mux.HandleFunc("GET /api/v1/shelves", api.ListShelves)
	mux.HandleFunc("GET /api/v1/shelves/{id}", api.GetShelf)
	mux.HandleFunc("PUT /api/v1/shelves/{id}", api.UpdateShelf)
	mux.HandleFunc("DELETE /api/v1/shelves/{id}", api.ArchiveShelf)

	// parcels
	mux.HandleFunc("POST /api/v1/parcels", api.StoreParcel)
	mux.HandleFunc("GET /api/v1/parcels", api.ListParcels)
	mux.HandleFunc("GET /api/v1/parcels/{id}", api.GetParcel)
	mux.HandleFunc("PUT /api/v1/parcels/{id}", api.UpdateParcel)
	mux.HandleFunc("DELETE /api/v1/parcels/{id}", api.ArchiveParcel)
	mux.HandleFunc("POST /api/v1/parcels/{id}/move", api.MoveParcel)
	mux.HandleFunc("POST /api/v1/parcels/{id}/return", api.ReturnParcel)
	mux.HandleFunc("POST /api/v1/parcels/{id}/stranded", api.MarkStranded)

	// audits
	mux.HandleFunc("POST /api/v1/audits", api.CreateAudit)
	mux.HandleFunc("GET /api/v1/audits", api.ListAudits)
	mux.HandleFunc("GET /api/v1/audits/{id}", api.GetAudit)
	mux.HandleFunc("GET /api/v1/audits/{id}/items", api.ListAuditItems)
	mux.HandleFunc("POST /api/v1/audits/{id}/actual", api.RegisterAuditActual)
	mux.HandleFunc("POST /api/v1/audits/{id}/submit", api.SubmitAudit)
	mux.HandleFunc("GET /api/v1/audits/{id}/discrepancies", api.ListAuditDiscrepancies)

	// audit discrepancies
	mux.HandleFunc("POST /api/v1/audit-discrepancies/{id}/confirm", api.ConfirmAuditDiscrepancy)

	return loggingMiddleware(mux, logger)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	size   int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Write(b []byte) (int, error) {
	n, err := sr.ResponseWriter.Write(b)
	sr.size += n
	return n, err
}

func loggingMiddleware(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sr := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sr, r)
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		logger.Info("http",
			"method", r.Method,
			"path", r.URL.Path,
			"status", sr.status,
			"size", sr.size,
			"duration", time.Since(start).String(),
			"operator", r.Header.Get("X-Operator"),
			"remote", host,
		)
	})
}
