// Package health serves liveness and readiness. Readiness reports config only.
// This process does not open a database connection in M001.1.
package health

import (
	"net/http"

	"suturehook/gateway/internal/httpx"
)

type statusBody struct {
	Status string `json:"status"`
}

type readyBody struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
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

// Ready reports that startup configuration was accepted.
func Ready(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		httpx.JSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed"})
		return
	}
	httpx.JSON(w, http.StatusOK, readyBody{
		Status: "ready",
		Checks: map[string]string{"config": "ok"},
	})
}
