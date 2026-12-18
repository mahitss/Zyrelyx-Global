// Package httpx writes JSON responses without echoing internal errors.
package httpx

import (
	"encoding/json"
	"log"
	"net/http"
)

// JSON sets the content type and writes a single JSON document.
func JSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("write json response: %v", err)
	}
}
