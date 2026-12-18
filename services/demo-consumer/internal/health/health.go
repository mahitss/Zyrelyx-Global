package health

import (
	"net/http"

	"suturehook/demo-consumer/internal/httpx"
)

type statusBody struct {
	Status string `json:"status"`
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
