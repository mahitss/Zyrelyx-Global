package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"

	"suturehook/gateway/internal/healer"
	"suturehook/gateway/internal/httpx"
	"suturehook/gateway/internal/store"
)

// Healer runs one quarantined event through the policy gate.
type Healer interface {
	Heal(ctx context.Context, eventID string) (healer.Result, error)
}

func (h *Handler) healEvent(w http.ResponseWriter, r *http.Request, eventID string) {
	if h.Healer == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "healer_unconfigured"})
		return
	}
	if !uuidPattern.MatchString(eventID) {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_event_id"})
		return
	}
	result, err := h.Healer.Heal(r.Context(), eventID)
	if errors.Is(err, store.ErrNotFound) {
		httpx.JSON(w, http.StatusNotFound, map[string]string{"error": "event_not_found"})
		return
	}
	if errors.Is(err, healer.ErrNotQuarantined) {
		httpx.JSON(w, http.StatusConflict, map[string]string{"error": "event_not_quarantined"})
		return
	}
	if err != nil {
		log.Printf("heal: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "heal_failed"})
		return
	}
	httpx.JSON(w, http.StatusCreated, result)
}

func (h *Handler) listHealing(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database_unconfigured"})
		return
	}
	routeID := strings.TrimSpace(r.URL.Query().Get("route_id"))
	if routeID != "" && !uuidPattern.MatchString(routeID) {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_route_id"})
		return
	}
	limit, err := parseLimit(r.URL.Query().Get("limit"))
	if err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_limit"})
		return
	}
	runs, err := h.Store.ListHealingRuns(r.Context(), routeID, limit)
	if err != nil {
		log.Printf("list healing: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"healing_runs": runs})
}

func (h *Handler) getHealing(w http.ResponseWriter, r *http.Request, id string) {
	if h.Store == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database_unconfigured"})
		return
	}
	if !uuidPattern.MatchString(id) {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_healing_run_id"})
		return
	}
	run, err := h.Store.GetHealingRun(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		httpx.JSON(w, http.StatusNotFound, map[string]string{"error": "healing_run_not_found"})
		return
	}
	if err != nil {
		log.Printf("get healing: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
		return
	}
	httpx.JSON(w, http.StatusOK, run)
}

func (h *Handler) listApprovals(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database_unconfigured"})
		return
	}
	decision := strings.TrimSpace(r.URL.Query().Get("decision"))
	if decision != "" && decision != "pending" && decision != "approved" && decision != "rejected" {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_decision"})
		return
	}
	limit, err := parseLimit(r.URL.Query().Get("limit"))
	if err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_limit"})
		return
	}
	items, err := h.Store.ListApprovals(r.Context(), decision, limit)
	if err != nil {
		log.Printf("list approvals: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"approvals": items})
}
