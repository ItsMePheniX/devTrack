package handlers

import (
	"context"
	"net/http"
	"time"

	"devtrack/internal/httpx"
)

// Ready handles GET /ready. Unlike /health (is the process alive?), it
// checks dependencies, so a load balancer stops sending traffic to an
// instance that can't reach the database.
func (a *API) Ready(w http.ResponseWriter, r *http.Request) error {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := a.pool.Ping(ctx); err != nil {
		a.log.WarnContext(r.Context(), "readiness check failed", "err", err)
		return &httpx.Error{Status: http.StatusServiceUnavailable, Code: "not_ready", Message: "database unavailable"}
	}
	return httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}
