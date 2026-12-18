// Package gatewayhttp assembles the public HTTP surface.
package gatewayhttp

import (
	"net/http"

	"suturehook/gateway/internal/config"
	"suturehook/gateway/internal/health"
	"suturehook/gateway/internal/http/middleware"
)

// New returns the gateway handler chain.
func New(cfg config.Config) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health.Live)
	mux.HandleFunc("HEAD /healthz", health.Live)
	mux.HandleFunc("GET /readyz", health.Ready)
	mux.HandleFunc("HEAD /readyz", health.Ready)

	limiter := middleware.NewRateLimiter(cfg.RateLimitRPS, cfg.RateLimitBurst)
	var handler http.Handler = mux
	handler = preflight(handler)
	handler = limiter.Middleware(handler)
	handler = middleware.Recover(handler)
	handler = middleware.SecurityHeaders(cfg.AllowedOrigins)(handler)
	handler = middleware.RequestID(handler)
	return handler
}

func preflight(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
