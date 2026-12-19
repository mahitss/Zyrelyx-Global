// Package api exposes route, event, and audit reads and route creation.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"suturehook/gateway/internal/httpx"
	"suturehook/gateway/internal/security"
	"suturehook/gateway/internal/simulator"
	"suturehook/gateway/internal/store"
	"suturehook/gateway/internal/ws"
)

const maxAPIBody = 64 << 10

var (
	slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	statuses    = map[string]struct{}{
		"received": {}, "delivered": {}, "dlq": {}, "healing": {}, "replaying": {}, "failed": {},
	}
	riskTiers = map[string]struct{}{"low": {}, "medium": {}, "high": {}}
)

// Repository is the control-plane store surface.
type Repository interface {
	CreateRoute(ctx context.Context, in store.NewRoute) (store.Route, error)
	ListRoutes(ctx context.Context, limit int) ([]store.PublicRoute, error)
	ListEvents(ctx context.Context, filter store.EventFilter) ([]store.Event, error)
	ListAuditLogs(ctx context.Context, limit int) ([]store.AuditEntry, error)
	VerifyAuditChain(ctx context.Context) (store.ChainReport, error)
	ListDLQClusters(ctx context.Context, routeID string) ([]store.EventCluster, error)
	AppendAuditLog(ctx context.Context, in store.NewAudit) (int64, error)
	ListHealingRuns(ctx context.Context, routeID string, limit int) ([]store.HealingRun, error)
	GetHealingRun(ctx context.Context, id string) (store.HealingRun, error)
	ListApprovals(ctx context.Context, decision string, limit int) ([]store.Approval, error)
}

// Handler serves /api/*.
type Handler struct {
	Store           Repository
	Box             *security.Box
	AllowPrivate    bool
	Healer          Healer
	Gate            Gate
	Replay          Replayer
	Secret          []byte
	Dev             bool
	ControlUser     string
	ControlPassword string
	ControlPassHash string
	ControlRole     string
	Tickets         *ws.Tickets
	Events          ws.Publisher
	Simulator       *simulator.Sender
}

// ServeHTTP dispatches the control-plane routes.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/auth/login":
		h.login(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/auth/logout":
		h.logout(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/api/auth/me":
		h.me(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/ws/ticket":
		h.wsTicket(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/simulator/send":
		h.simulate(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/routes":
		h.createRoute(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/api/routes":
		h.listRoutes(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/api/events":
		h.listEvents(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/api/events/clusters":
		h.listClusters(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/api/audit-logs":
		h.listAudit(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/api/audit-logs/verify":
		h.verifyAudit(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/api/healing-runs":
		h.listHealing(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/api/approvals":
		h.listApprovals(w, r)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/events/") && strings.HasSuffix(r.URL.Path, "/heal"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/events/"), "/heal")
		h.healEvent(w, r, id)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/healing-runs/"):
		h.getHealing(w, r, strings.TrimPrefix(r.URL.Path, "/api/healing-runs/"))
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/approvals/") && strings.HasSuffix(r.URL.Path, "/decision"):
		h.decideApproval(w, r, strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/approvals/"), "/decision"))
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/routes/") && strings.HasSuffix(r.URL.Path, "/rollback"):
		h.rollbackRoute(w, r, strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/routes/"), "/rollback"))
	case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/transforms/") && strings.HasSuffix(r.URL.Path, "/replay"):
		h.replayTransform(w, r)
	default:
		httpx.JSON(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	}
}

type createRouteRequest struct {
	Slug           string          `json:"slug"`
	Name           string          `json:"name"`
	SigningSecret  string          `json:"signing_secret"`
	DownstreamURL  string          `json:"downstream_url"`
	ExpectedSchema json.RawMessage `json:"expected_schema"`
	RiskTier       string          `json:"risk_tier"`
}

func (h *Handler) createRoute(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database_unconfigured"})
		return
	}
	if h.Box == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "encryption_unconfigured"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAPIBody)
	defer r.Body.Close()
	var req createRouteRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}
	req.Slug = strings.TrimSpace(req.Slug)
	req.Name = strings.TrimSpace(req.Name)
	req.RiskTier = strings.TrimSpace(req.RiskTier)
	if !slugPattern.MatchString(req.Slug) || len(req.Slug) > 128 {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_slug"})
		return
	}
	if req.Name == "" || len(req.Name) > 200 {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_name"})
		return
	}
	if _, ok := riskTiers[req.RiskTier]; !ok {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_risk_tier"})
		return
	}
	if len(req.SigningSecret) < 16 || strings.ContainsAny(req.SigningSecret, " \t\r\n") {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_signing_secret"})
		return
	}
	if err := security.ValidateDownstreamURL(req.DownstreamURL, h.AllowPrivate); err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_downstream_url"})
		return
	}
	schema := req.ExpectedSchema
	if len(schema) == 0 {
		schema = json.RawMessage(`{}`)
	} else if !json.Valid(schema) || schema[0] != '{' {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_expected_schema"})
		return
	}
	encrypted, err := h.Box.Encrypt([]byte(req.SigningSecret))
	if err != nil {
		log.Printf("route secret encrypt: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "encryption_failed"})
		return
	}
	created, err := h.Store.CreateRoute(r.Context(), store.NewRoute{
		Slug:               req.Slug,
		Name:               req.Name,
		UpstreamSecretHash: security.HashSecret(req.SigningSecret),
		UpstreamSecretEnc:  encrypted,
		DownstreamURL:      req.DownstreamURL,
		ExpectedSchema:     schema,
		RiskTier:           req.RiskTier,
	})
	if errors.Is(err, store.ErrConflict) {
		httpx.JSON(w, http.StatusConflict, map[string]string{"error": "slug_taken"})
		return
	}
	if err != nil {
		log.Printf("create route: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
		return
	}
	meta, _ := json.Marshal(map[string]string{"slug": created.Slug})
	if _, err := h.Store.AppendAuditLog(r.Context(), store.NewAudit{
		Actor:        "gateway",
		Action:       "route.created",
		ResourceType: "route",
		ResourceID:   created.ID,
		Metadata:     meta,
	}); err != nil {
		log.Printf("route audit: %v", err)
	}
	httpx.JSON(w, http.StatusCreated, created.Public())
}

func (h *Handler) listRoutes(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database_unconfigured"})
		return
	}
	limit, err := parseLimit(r.URL.Query().Get("limit"))
	if err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_limit"})
		return
	}
	routes, err := h.Store.ListRoutes(r.Context(), limit)
	if err != nil {
		log.Printf("list routes: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"routes": routes})
}

func (h *Handler) listEvents(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database_unconfigured"})
		return
	}
	query := r.URL.Query()
	filter := store.EventFilter{RouteID: strings.TrimSpace(query.Get("route_id")), Status: strings.TrimSpace(query.Get("status"))}
	if filter.RouteID != "" && !uuidPattern.MatchString(filter.RouteID) {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_route_id"})
		return
	}
	if filter.Status != "" {
		if _, ok := statuses[filter.Status]; !ok {
			httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_status"})
			return
		}
	}
	limit, err := parseLimit(query.Get("limit"))
	if err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_limit"})
		return
	}
	filter.Limit = limit
	events, err := h.Store.ListEvents(r.Context(), filter)
	if err != nil {
		log.Printf("list events: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"events": events})
}

func (h *Handler) listClusters(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database_unconfigured"})
		return
	}
	routeID := strings.TrimSpace(r.URL.Query().Get("route_id"))
	if routeID != "" && !uuidPattern.MatchString(routeID) {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_route_id"})
		return
	}
	clusters, err := h.Store.ListDLQClusters(r.Context(), routeID)
	if err != nil {
		log.Printf("list clusters: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"clusters": clusters})
}

func (h *Handler) verifyAudit(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database_unconfigured"})
		return
	}
	report, err := h.Store.VerifyAuditChain(r.Context())
	if err != nil {
		log.Printf("verify audit: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
		return
	}
	httpx.JSON(w, http.StatusOK, report)
}

func (h *Handler) listAudit(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database_unconfigured"})
		return
	}
	limit, err := parseLimit(r.URL.Query().Get("limit"))
	if err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_limit"})
		return
	}
	entries, err := h.Store.ListAuditLogs(r.Context(), limit)
	if err != nil {
		log.Printf("list audit: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"audit_logs": entries})
}

func parseLimit(raw string) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return 50, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 100 {
		return 0, io.EOF
	}
	return n, nil
}
