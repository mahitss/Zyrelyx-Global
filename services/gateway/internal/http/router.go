// Package gatewayhttp assembles the public HTTP surface.
package gatewayhttp

import (
	"context"
	"net/http"
	"time"

	"suturehook/gateway/internal/api"
	"suturehook/gateway/internal/auth"
	"suturehook/gateway/internal/config"
	"suturehook/gateway/internal/healer"
	"suturehook/gateway/internal/health"
	"suturehook/gateway/internal/http/middleware"
	"suturehook/gateway/internal/ingress"
	"suturehook/gateway/internal/replay"
	"suturehook/gateway/internal/security"
	"suturehook/gateway/internal/simulator"
	"suturehook/gateway/internal/store"
	"suturehook/gateway/internal/ws"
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

	hub := ws.NewHub()
	tickets := ws.NewTickets()
	origins := make(map[string]struct{}, len(cfg.AllowedOrigins))
	for _, origin := range cfg.AllowedOrigins {
		origins[origin] = struct{}{}
	}
	mux.Handle("GET /ws/events", ws.ClearDeadlinesOnHijack(&ws.Handler{
		Hub: hub, Tickets: tickets, Secret: []byte(cfg.JWTSecret), Origins: origins,
	}))

	allowPrivate := cfg.Dev || cfg.AllowPrivateDownstream
	if deps.Store != nil {
		apiHandler := &api.Handler{
			Store: deps.Store, Box: deps.Box, AllowPrivate: allowPrivate, Gate: deps.Store,
			Secret: []byte(cfg.JWTSecret), Dev: cfg.Dev,
			ControlUser: cfg.ControlUser, ControlPassword: cfg.ControlPassword,
			ControlPassHash: cfg.ControlPassHash, ControlRole: cfg.ControlRole,
			Tickets: tickets, Events: hub,
			Simulator: &simulator.Sender{
				SecretFor: func(ctx context.Context, slug string) (string, error) {
					route, err := deps.Store.GetRouteBySlug(ctx, slug)
					if err != nil {
						return "", err
					}
					return route.UpstreamSecretEnc, nil
				},
				Box:     deps.Box,
				BaseURL: "http://127.0.0.1:" + cfg.Port,
				Client:  &http.Client{Timeout: 20 * time.Second},
			},
		}
		ingressHandler := ingress.NewHandler(deps.Store, deps.Box, allowPrivate)
		ingressHandler.Events = hub
		if cfg.PolicyEngineURL != "" {
			engine := healer.HTTPEvaluator{BaseURL: cfg.PolicyEngineURL}
			apiHandler.Healer = &healer.Orchestrator{
				Store:    deps.Store,
				Provider: cfg.LLMProvider,
				APIKey:   cfg.LLMAPIKey,
				Model:    cfg.LLMModel,
				Engine:   engine,
				Events:   hub,
			}
			ingressHandler.Engine = engine
			apiHandler.Replay = &replay.Worker{
				Store: deps.Store, Box: deps.Box, Engine: engine, AllowPrivate: allowPrivate, Events: hub,
			}
		}
		// Session cookies are SameSite=None in production, so writes from a
		// foreign origin must be rejected before the JSON body is decoded.
		mux.Handle("/api/", middleware.SameOrigin(cfg.AllowedOrigins)(auth.Middleware([]byte(cfg.JWTSecret), apiHandler)))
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
