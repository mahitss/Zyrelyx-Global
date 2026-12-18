// Package health serves liveness and database readiness.
package health

import (
	"context"
	"net/http"

	"suturehook/gateway/internal/httpx"
)

// Pinger is satisfied by the Postgres store.
type Pinger interface {
	Ping(context.Context) error
}

type statusBody struct {
	Status string `json:"status"`
}

type readyBody struct {
	Status string `json:"status"`
	DB     string `json:"db"`
}

// Live reports that the process is serving HTTP.
func Live(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		httpx.JSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed"})
		return
	}
	httpx.JSON(w, http.StatusOK, statusBody{Status: "ok"})
}

// Ready reports whether Postgres is configured and reachable.
// Dev without DATABASE_URL returns 503 {"status":"degraded","db":"unconfigured"}.
func Ready(db Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			httpx.JSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed"})
			return
		}
		if db == nil {
			httpx.JSON(w, http.StatusServiceUnavailable, readyBody{Status: "degraded", DB: "unconfigured"})
			return
		}
		if err := db.Ping(r.Context()); err != nil {
			httpx.JSON(w, http.StatusServiceUnavailable, readyBody{Status: "unavailable", DB: "unreachable"})
			return
		}
		httpx.JSON(w, http.StatusOK, readyBody{Status: "ready", DB: "ok"})
	}
}
