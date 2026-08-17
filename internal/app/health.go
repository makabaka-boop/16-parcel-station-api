package app

import "net/http"

// Health 健康检查：校验数据库连通性
func (a *API) Health(w http.ResponseWriter, r *http.Request) {
	status := "ok"
	dbState := "ok"
	if err := a.svc.store.Ping(r.Context()); err != nil {
		status = "degraded"
		dbState = "error"
		writeJSON(w, http.StatusServiceUnavailable, Response{
			Code: CodeInternal, Message: "db unavailable",
			Data: map[string]string{"status": status, "db": dbState, "error": err.Error()},
		})
		return
	}
	writeOK(w, map[string]string{"status": status, "db": dbState})
}
