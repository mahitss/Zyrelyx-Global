package middleware

import (
	"net/http"
	"strings"

	"suturehook/gateway/internal/httpx"
)

// SameOrigin rejects browser-initiated cross-site writes. Production session
// cookies are SameSite=None, so a form or fetch from a foreign site carries
// them on simple requests. Any request that presents an Origin must present
// one on the allowlist; requests without an Origin (servers, curl, the e2e
// client) pass. GET, HEAD, and preflights are never blocked.
func SameOrigin(origins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(origins))
	for _, origin := range origins {
		if origin == "" || strings.Contains(origin, "*") {
			continue
		}
		allowed[origin] = struct{}{}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}
			origin := r.Header.Get("Origin")
			if origin == "" {
				next.ServeHTTP(w, r)
				return
			}
			if _, ok := allowed[origin]; !ok {
				httpx.JSON(w, http.StatusForbidden, map[string]string{"error": "origin_rejected"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
