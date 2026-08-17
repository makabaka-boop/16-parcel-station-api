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
	mux.HandleFunc("GET /api/v1/stats/notify", api.NotifyStats)
	mux.HandleFunc("GET /api/v1/logs", api.ListLogs)

	// pickup
	mux.HandleFunc("POST /api/v1/pickup", api.Pickup)
	mux.HandleFunc("GET /api/v1/pickup/records", api.ListPickupRecords)

	// notifications: templates
	mux.HandleFunc("POST /api/v1/notify/templates", api.CreateNotifyTemplate)
	mux.HandleFunc("GET /api/v1/notify/templates", api.ListNotifyTemplates)
	mux.HandleFunc("GET /api/v1/notify/templates/{id}", api.GetNotifyTemplate)
	mux.HandleFunc("PUT /api/v1/notify/templates/{id}", api.UpdateNotifyTemplate)
	mux.HandleFunc("DELETE /api/v1/notify/templates/{id}", api.ArchiveNotifyTemplate)

	// notifications: tasks & send records
	mux.HandleFunc("GET /api/v1/notify/tasks", api.ListNotifyTasks)
	mux.HandleFunc("POST /api/v1/notify/tasks/{id}/resend", api.ResendNotifyTask)
	mux.HandleFunc("POST /api/v1/notify/tasks/{id}/result", api.RegisterNotifyResult)
	mux.HandleFunc("GET /api/v1/notify/send-records", api.ListNotifySendRecords)
	mux.HandleFunc("POST /api/v1/notify/reminders/generate", api.GenerateReminders)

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
