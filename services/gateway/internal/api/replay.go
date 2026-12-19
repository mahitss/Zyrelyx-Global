package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"suturehook/gateway/internal/auth"
	"suturehook/gateway/internal/httpx"
	"suturehook/gateway/internal/replay"
	"suturehook/gateway/internal/store"
	"suturehook/gateway/internal/ws"
)

// Gate applies approval and rollback transactions.
type Gate interface {
	DecideApproval(ctx context.Context, approvalID string, in store.DecisionInput) error
	RollbackRouteTransform(ctx context.Context, routeID, actor string) error
}

// Replayer runs canary replay.
type Replayer interface {
	Replay(ctx context.Context, routeID, transformID string) (replay.Result, error)
}

type decisionRequest struct {
	Decision  string `json:"decision"`
	DecidedBy string `json:"decided_by"`
	Note      string `json:"note"`
}

func (h *Handler) decideApproval(w http.ResponseWriter, r *http.Request, approvalID string) {
	if h.Gate == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database_unconfigured"})
		return
	}
	if !uuidPattern.MatchString(approvalID) {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_approval_id"})
		return
	}
	actor := auth.Subject(r.Context())
	if actor == "" {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAPIBody)
	defer r.Body.Close()
	var req decisionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}
	err := h.Gate.DecideApproval(r.Context(), approvalID, store.DecisionInput{
		Decision: req.Decision, DecidedBy: actor, Note: req.Note,
	})
	if errors.Is(err, store.ErrNotFound) {
		httpx.JSON(w, http.StatusNotFound, map[string]string{"error": "approval_not_found"})
		return
	}
	if errors.Is(err, store.ErrAlreadyDecided) || errors.Is(err, store.ErrInvalidState) {
		httpx.JSON(w, http.StatusConflict, map[string]string{"error": "invalid_decision"})
		return
	}
	if err != nil {
		log.Printf("decide approval: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
		return
	}
	if h.Events != nil {
		h.Events.Publish(ws.Event{Type: "approval.decided", At: time.Now().UTC(), Status: req.Decision, Detail: actor})
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"status": req.Decision})
}

func (h *Handler) rollbackRoute(w http.ResponseWriter, r *http.Request, routeID string) {
	if h.Gate == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database_unconfigured"})
		return
	}
	routeID = strings.Trim(routeID, "/")
	if !uuidPattern.MatchString(routeID) {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_route_id"})
		return
	}
	actor := auth.Subject(r.Context())
	if actor == "" {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}
	err := h.Gate.RollbackRouteTransform(r.Context(), routeID, actor)
	if errors.Is(err, store.ErrNotFound) {
		httpx.JSON(w, http.StatusNotFound, map[string]string{"error": "route_not_found"})
		return
	}
	if errors.Is(err, store.ErrInvalidState) {
		httpx.JSON(w, http.StatusConflict, map[string]string{"error": "nothing_to_rollback"})
		return
	}
	if err != nil {
		log.Printf("rollback: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
		return
	}
	if h.Events != nil {
		h.Events.Publish(ws.Event{Type: "transform.rolled_back", At: time.Now().UTC(), RouteID: routeID, Status: "rolled_back", Detail: actor})
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "rolled_back"})
}

func (h *Handler) replayTransform(w http.ResponseWriter, r *http.Request) {
	if h.Replay == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "replay_unconfigured"})
		return
	}
	routeID, transformID := splitReplayPath(r.URL.Path)
	if !uuidPattern.MatchString(routeID) || !uuidPattern.MatchString(transformID) {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_replay_path"})
		return
	}
	result, err := h.Replay.Replay(r.Context(), routeID, transformID)
	if errors.Is(err, store.ErrNotFound) {
		httpx.JSON(w, http.StatusNotFound, map[string]string{"error": "transform_not_found"})
		return
	}
	if errors.Is(err, store.ErrInvalidState) {
		httpx.JSON(w, http.StatusConflict, map[string]string{"error": "transform_not_replayable"})
		return
	}
	if errors.Is(err, replay.ErrNoDLQ) {
		httpx.JSON(w, http.StatusConflict, map[string]string{"error": "no_dlq_events"})
		return
	}
	if err != nil {
		log.Printf("replay: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "replay_failed"})
		return
	}
	if result.Status == "canary_failed" {
		httpx.JSON(w, http.StatusUnprocessableEntity, result)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

func splitReplayPath(path string) (string, string) {
	rest := strings.TrimPrefix(path, "/api/routes/")
	rest = strings.TrimSuffix(rest, "/replay")
	routeID, transformPath, ok := strings.Cut(rest, "/transforms/")
	if !ok {
		return "", ""
	}
	return routeID, transformPath
}
