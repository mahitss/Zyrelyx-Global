// Package gatewayhttp assembles the public HTTP surface.
package gatewayhttp

import (
	"net/http"

	"suturehook/gateway/internal/api"
	"suturehook/gateway/internal/config"
	"suturehook/gateway/internal/healer"
	"suturehook/gateway/internal/health"
	"suturehook/gateway/internal/http/middleware"
	"suturehook/gateway/internal/ingress"
	"suturehook/gateway/internal/replay"
	"suturehook/gateway/internal/security"
	"suturehook/gateway/internal/store"
)

// Dependencies are the process services mounted on the router.
type Dependencies struct {
	Store *store.Store
	Box   *security.Box
}

// New returns the gateway handler chain.
func New(cfg config.Config, deps Dependencies) http.Handler {
	mux := http.NewServeMux()
	var pinger health.Pinger
	if deps.Store != nil {
		pinger = deps.Store
	}
	mux.HandleFunc("GET /healthz", health.Live)
	mux.HandleFunc("HEAD /healthz", health.Live)
	mux.Handle("GET /readyz", health.Ready(pinger))
	mux.Handle("HEAD /readyz", health.Ready(pinger))

	allowPrivate := cfg.Dev || cfg.AllowPrivateDownstream
	if deps.Store != nil {
		apiHandler := &api.Handler{Store: deps.Store, Box: deps.Box, AllowPrivate: allowPrivate, Gate: deps.Store}
		ingressHandler := ingress.NewHandler(deps.Store, deps.Box, allowPrivate)
		if cfg.PolicyEngineURL != "" {
			engine := healer.HTTPEvaluator{BaseURL: cfg.PolicyEngineURL}
			apiHandler.Healer = &healer.Orchestrator{
				Store:    deps.Store,
				Provider: cfg.LLMProvider,
				APIKey:   cfg.LLMAPIKey,
				Model:    cfg.LLMModel,
				Engine:   engine,
			}
			ingressHandler.Engine = engine
			apiHandler.Replay = &replay.Worker{
				Store: deps.Store, Box: deps.Box, Engine: engine, AllowPrivate: allowPrivate,
			}
		}
		mux.Handle("/api/", apiHandler)
		mux.Handle("POST /ingress/{slug}", ingressHandler)
	}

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
