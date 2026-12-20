// Package replay canaries one DLQ event and drains the rest only after a 2xx.
package replay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"suturehook/gateway/internal/healer"
	"suturehook/gateway/internal/ingress"
	"suturehook/gateway/internal/security"
	"suturehook/gateway/internal/store"
	"suturehook/gateway/internal/ws"
)

// ErrNoDLQ means the route has no quarantined events to canary.
var ErrNoDLQ = errors.New("no dlq events")

// Result is the replay outcome.
type Result struct {
	Status        string `json:"status"`
	CanaryEventID string `json:"canary_event_id,omitempty"`
	Drained       int    `json:"drained"`
	Failed        int    `json:"failed"`
	Reason        string `json:"reason,omitempty"`
}

// Repository is the persistence the worker needs.
type Repository interface {
	GetTransformVersion(ctx context.Context, id string) (store.TransformVersion, error)
	GetRouteDelivery(ctx context.Context, id string) (downstream string, schema json.RawMessage, err error)
	ListDLQEventsForReplay(ctx context.Context, routeID string, limit int) ([]store.ReplayCandidate, error)
	GetEncryptedPayload(ctx context.Context, eventID string) (string, error)
	UpdateEventDelivery(ctx context.Context, id string, delivery store.Delivery) error
	PromoteTransformVersion(ctx context.Context, routeID, transformID string, version int32) error
	AppendAuditLog(ctx context.Context, in store.NewAudit) (int64, error)
}

// Worker applies a verified transform to quarantined events.
type Worker struct {
	Store        Repository
	Box          *security.Box
	Engine       healer.Evaluator
	AllowPrivate bool
	Client       *http.Client
	Events       ws.Publisher
}

// Replay canaries the oldest DLQ event and drains the queue only after success.
func (w *Worker) Replay(ctx context.Context, routeID, transformID string) (Result, error) {
	version, err := w.Store.GetTransformVersion(ctx, transformID)
	if err != nil {
		return Result{}, err
	}
	if version.RouteID != routeID {
		return Result{}, store.ErrNotFound
	}
	// rolled_back versions were live once: replaying one is the un-rollback path.
	if version.Status != "staged" && version.Status != "active" && version.Status != "rolled_back" {
		return Result{}, store.ErrInvalidState
	}
	downstream, schema, err := w.Store.GetRouteDelivery(ctx, routeID)
	if err != nil {
		return Result{}, err
	}
	events, err := w.Store.ListDLQEventsForReplay(ctx, routeID, 100)
	if err != nil {
		return Result{}, err
	}
	if len(events) == 0 {
		// A rolled_back version has no quarantined rows left to canary (the
		// earlier drain delivered them). It was already verified and live, so
		// restore it directly instead of failing the un-rollback.
		if version.Status == "rolled_back" {
			if err := w.Store.PromoteTransformVersion(ctx, routeID, transformID, version.Version); err != nil {
				return Result{}, err
			}
			w.publish(ws.Event{Type: "transform.promoted", At: time.Now().UTC(), RouteID: routeID, Status: "active", Detail: transformID})
			w.publish(ws.Event{Type: "replay.completed", At: time.Now().UTC(), RouteID: routeID, Status: "promoted", Detail: transformID})
			return Result{Status: "promoted", Drained: 0, Failed: 0}, nil
		}
		return Result{}, ErrNoDLQ
	}
	var rules []healer.Rule
	if err := json.Unmarshal(version.Rules, &rules); err != nil {
		return Result{}, err
	}
	canary := events[0]
	status, reason := w.deliver(ctx, downstream, schema, rules, canary)
	if status < 200 || status >= 300 {
		_ = w.Store.UpdateEventDelivery(ctx, canary.ID, store.Delivery{
			Status: "dlq", HTTPStatus: statusPtr(status), ErrorReason: reason,
		})
		w.audit(ctx, "canary.failed", canary.ID, map[string]any{"route_id": routeID, "transform_id": transformID, "reason": reason})
		w.publish(ws.Event{Type: "replay.completed", At: time.Now().UTC(), RouteID: routeID, EventID: canary.ID, Status: "canary_failed", Detail: reason})
		return Result{Status: "canary_failed", CanaryEventID: canary.ID, Reason: reason}, nil
	}
	if err := w.Store.PromoteTransformVersion(ctx, routeID, transformID, version.Version); err != nil {
		return Result{}, err
	}
	w.publish(ws.Event{Type: "transform.promoted", At: time.Now().UTC(), RouteID: routeID, Status: "active", Detail: transformID})
	if err := w.Store.UpdateEventDelivery(ctx, canary.ID, store.Delivery{
		Status: "delivered", HTTPStatus: statusPtr(status),
	}); err != nil {
		return Result{}, err
	}
	drained := 1
	failed := 0
	for _, event := range events[1:] {
		code, why := w.deliver(ctx, downstream, schema, rules, event)
		delivery := store.Delivery{ErrorReason: why, HTTPStatus: statusPtr(code)}
		if code >= 200 && code < 300 {
			delivery.Status = "delivered"
			drained++
		} else {
			delivery.Status = "dlq"
			failed++
		}
		if err := w.Store.UpdateEventDelivery(ctx, event.ID, delivery); err != nil {
			return Result{}, err
		}
	}
	w.audit(ctx, "replay.completed", transformID, map[string]any{
		"route_id": routeID, "drained": drained, "failed": failed,
	})
	w.publish(ws.Event{Type: "replay.completed", At: time.Now().UTC(), RouteID: routeID, Status: "promoted", Detail: transformID})
	return Result{Status: "promoted", CanaryEventID: canary.ID, Drained: drained, Failed: failed}, nil
}

func (w *Worker) deliver(ctx context.Context, downstream string, schema json.RawMessage, rules []healer.Rule, event store.ReplayCandidate) (int, string) {
	cipher, err := w.Store.GetEncryptedPayload(ctx, event.ID)
	if err != nil || w.Box == nil {
		return 0, "payload_unavailable"
	}
	plain, err := w.Box.Decrypt(cipher)
	if err != nil {
		return 0, "decrypt_failed"
	}
	if w.Engine == nil {
		return 0, "transform_unavailable"
	}
	report, err := w.Engine.Evaluate(ctx, rules, plain, schema, 0)
	if err != nil || len(report.Transformed) == 0 {
		return 0, "transform_failed"
	}
	return forward(ctx, w.client(), downstream, report.Transformed, event.IdempotencyKey)
}

func (w *Worker) client() *http.Client {
	if w.Client != nil {
		return w.Client
	}
	return ingress.NewDownstreamClient(w.AllowPrivate)
}

func (w *Worker) publish(ev ws.Event) {
	if w.Events != nil {
		w.Events.Publish(ev)
	}
}

func (w *Worker) audit(ctx context.Context, action, resourceID string, metadata map[string]any) {
	raw, _ := json.Marshal(metadata)
	_, _ = w.Store.AppendAuditLog(ctx, store.NewAudit{
		Actor: "replay", Action: action, ResourceType: "webhook_event", ResourceID: resourceID, Metadata: raw,
	})
}

func forward(ctx context.Context, client *http.Client, downstream string, body []byte, idem string) (int, string) {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, downstream, bytes.NewReader(body))
	if err != nil {
		return 0, "downstream_unreachable"
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idem)
	req.Header.Set("X-SutureHook-Replayed", "true")
	resp, err := client.Do(req)
	if err != nil {
		if isTimeout(err) {
			return 0, "downstream_timeout"
		}
		return 0, "downstream_unreachable"
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, ""
	}
	return resp.StatusCode, "downstream_status_" + itoa(resp.StatusCode)
}

func statusPtr(code int) *int32 {
	if code <= 0 {
		return nil
	}
	value := int32(code)
	return &value
}

func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
