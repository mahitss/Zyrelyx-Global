package middleware

import (
	"log"
	"net/http"

	"suturehook/gateway/internal/httpx"
)

// Recover turns a panic into a generic 500. The panic value is not written
// to the response.
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic recovered request_id=%s", RequestIDFromContext(r.Context()))
				httpx.JSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}
