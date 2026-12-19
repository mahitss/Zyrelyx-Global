// Package ingress accepts signed webhooks and forwards them to a route's downstream URL.
package ingress

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"suturehook/gateway/internal/healer"
	"suturehook/gateway/internal/http/middleware"
	"suturehook/gateway/internal/httpx"
	"suturehook/gateway/internal/security"
	"suturehook/gateway/internal/store"
	"suturehook/gateway/internal/ws"
)

const maxBodyBytes = 1 << 20

// Repository is the store surface ingress needs.
type Repository interface {
	GetRouteBySlug(ctx context.Context, slug string) (store.Route, error)
	InsertEvent(ctx context.Context, in store.NewEvent) (id string, duplicate bool, err error)
	UpdateEventDelivery(ctx context.Context, id string, delivery store.Delivery) error
	AppendAuditLog(ctx context.Context, in store.NewAudit) (int64, error)
	GetActiveRules(ctx context.Context, routeID string, version int32) (json.RawMessage, error)
}

// Handler is the webhook reverse proxy.
type Handler struct {
	Store        Repository
	Box          *security.Box
	AllowPrivate bool
	Client       *http.Client
	Engine       healer.Evaluator
	Events       ws.Publisher
}

// NewHandler builds a handler with a 10 second downstream client.
func NewHandler(repo Repository, box *security.Box, allowPrivate bool) *Handler {
	return &Handler{
		Store:        repo,
		Box:          box,
		AllowPrivate: allowPrivate,
		Client:       newClient(allowPrivate),
	}
}

// ServeHTTP handles POST /ingress/{slug}.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database_unconfigured"})
		return
	}
	if h.Box == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "encryption_unconfigured"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httpx.JSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "payload_too_large"})
			return
		}
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_body"})
		return
	}

	slug := r.PathValue("slug")
	route, err := h.Store.GetRouteBySlug(r.Context(), slug)
	if errors.Is(err, store.ErrNotFound) {
		httpx.JSON(w, http.StatusNotFound, map[string]string{"error": "route_not_found"})
		return
	}
	if err != nil {
		log.Printf("ingress lookup: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
		return
	}
	switch route.Status {
	case "paused":
		httpx.JSON(w, http.StatusLocked, map[string]string{"error": "route_paused"})
		return
	case "quarantined":
		httpx.JSON(w, http.StatusLocked, map[string]string{"error": "route_quarantined"})
		return
	}

	secret, err := h.Box.Decrypt(route.UpstreamSecretEnc)
	if err != nil || len(secret) == 0 {
		log.Printf("ingress secret decrypt failed route=%s", route.ID)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "signing_secret_unavailable"})
		return
	}
	if err := security.Verify(secret, body, r.Header.Get("X-SutureHook-Signature")); err != nil {
		h.audit(r.Context(), "signature.rejected", "route", route.ID, map[string]any{
			"slug": route.Slug,
		})
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_signature"})
		return
	}

	idem := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idem == "" {
		sum := sha256.Sum256(body)
		idem = hex.EncodeToString(sum[:])
	}
	if len(idem) > 200 {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_idempotency_key"})
		return
	}

	redacted, err := redactBody(body)
	if err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_body"})
		return
	}
	encrypted, err := h.Box.Encrypt(body)
	if err != nil {
		log.Printf("ingress encrypt failed route=%s", route.ID)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "encryption_failed"})
		return
	}
	headers, _ := json.Marshal(map[string]string{
		"content_type":    r.Header.Get("Content-Type"),
		"idempotency_key": idem,
		"request_id":      middleware.RequestIDFromContext(r.Context()),
	})

	eventID, duplicate, err := h.Store.InsertEvent(r.Context(), store.NewEvent{
		RouteID:            route.ID,
		IdempotencyKey:     idem,
		RawHeaders:         headers,
		RedactedPayload:    redacted,
		OriginalPayloadEnc: encrypted,
		SignatureValid:     true,
	})
	if err != nil {
		log.Printf("ingress insert: %v", err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
		return
	}
	if duplicate {
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "deduplicated", "event_id": eventID})
		return
	}

	outbound := body
	if route.ActiveTransformVersion != nil && *route.ActiveTransformVersion > 0 {
		next, reason := h.applyActiveTransform(r.Context(), route, body)
		if reason != "" {
			h.quarantine(w, r, route.ID, eventID, 0, reason)
			return
		}
		outbound = next
	}
	status, reason := h.forward(r, route.DownstreamURL, outbound, idem, false)
	delivery := store.Delivery{ErrorReason: reason}
	if status >= 200 && status < 300 {
		code := int32(status)
		delivery.Status = "delivered"
		delivery.HTTPStatus = &code
		if err := h.Store.UpdateEventDelivery(r.Context(), eventID, delivery); err != nil {
			log.Printf("ingress delivery update event=%s: %v", eventID, err)
			httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
			return
		}
		h.publish(ws.Event{Type: "ingress.delivered", At: time.Now().UTC(), RouteID: route.ID, EventID: eventID, Status: "delivered"})
		httpx.JSON(w, http.StatusOK, map[string]any{
			"status":      "delivered",
			"event_id":    eventID,
			"http_status": status,
		})
		return
	}

	h.quarantine(w, r, route.ID, eventID, status, reason)
}

func (h *Handler) applyActiveTransform(ctx context.Context, route store.Route, body []byte) ([]byte, string) {
	if h.Engine == nil {
		return nil, "transform_unavailable"
	}
	rulesRaw, err := h.Store.GetActiveRules(ctx, route.ID, *route.ActiveTransformVersion)
	if err != nil || len(rulesRaw) == 0 {
		return nil, "transform_unavailable"
	}
	var rules []healer.Rule
	if err := json.Unmarshal(rulesRaw, &rules); err != nil {
		return nil, "transform_invalid"
	}
	report, err := h.Engine.Evaluate(ctx, rules, body, route.ExpectedSchema, schemaFieldCount(route.ExpectedSchema))
	if err != nil || len(report.Transformed) == 0 || !report.Valid {
		return nil, "transform_failed"
	}
	return report.Transformed, ""
}

func (h *Handler) quarantine(w http.ResponseWriter, r *http.Request, routeID, eventID string, status int, reason string) {
	if reason == "" {
		reason = "downstream_failed"
	}
	var code *int32
	if status > 0 {
		value := int32(status)
		code = &value
	}
	if err := h.Store.UpdateEventDelivery(r.Context(), eventID, store.Delivery{
		Status: "dlq", HTTPStatus: code, ErrorReason: reason,
	}); err != nil {
		log.Printf("ingress dlq update event=%s: %v", eventID, err)
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store_unavailable"})
		return
	}
	h.audit(r.Context(), "event.quarantined_dlq", "webhook_event", eventID, map[string]any{
		"route_id": routeID, "http_status": status, "reason": reason,
	})
	h.publish(ws.Event{Type: "ingress.quarantined", At: time.Now().UTC(), RouteID: routeID, EventID: eventID, Status: "dlq", Detail: reason})
	httpx.JSON(w, http.StatusAccepted, map[string]any{
		"status": "quarantined", "event_id": eventID, "reason": reason,
	})
}

func (h *Handler) forward(r *http.Request, downstream string, body []byte, idem string, replayed bool) (int, string) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, downstream, bytes.NewReader(body))
	if err != nil {
		return 0, "downstream_unreachable"
	}
	if contentType := r.Header.Get("Content-Type"); contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Idempotency-Key", idem)
	if replayed {
		req.Header.Set("X-SutureHook-Replayed", "true")
	}
	resp, err := h.client().Do(req)
	if err != nil {
		if isTimeout(err) {
			return 0, "downstream_timeout"
		}
		return 0, "downstream_unreachable"
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, ""
	}
	return resp.StatusCode, "downstream_status_" + itoa(resp.StatusCode)
}

func (h *Handler) client() *http.Client {
	if h.Client != nil {
		return h.Client
	}
	return newClient(h.AllowPrivate)
}

func (h *Handler) publish(ev ws.Event) {
	if h.Events != nil {
		h.Events.Publish(ev)
	}
}

func (h *Handler) audit(ctx context.Context, action, resourceType, resourceID string, metadata map[string]any) {
	raw, err := json.Marshal(metadata)
	if err != nil {
		raw = []byte(`{}`)
	}
	if _, err := h.Store.AppendAuditLog(ctx, store.NewAudit{
		Actor:        "gateway",
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Metadata:     raw,
	}); err != nil {
		log.Printf("ingress audit %s: %v", action, err)
	}
}

func redactBody(body []byte) ([]byte, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return []byte(`{}`), nil
	}
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		sum := sha256.Sum256(body)
		return json.Marshal(map[string]any{
			"_non_json": true,
			"_sha256":   hex.EncodeToString(sum[:]),
		})
	}
	redacted := security.Redact(value)
	switch redacted.(type) {
	case map[string]any:
		return json.Marshal(redacted)
	default:
		return json.Marshal(map[string]any{"_value": redacted})
	}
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

// NewDownstreamClient is the SSRF-guarded client used for downstream delivery.
func NewDownstreamClient(allowPrivate bool) *http.Client {
	return newClient(allowPrivate)
}

func schemaFieldCount(schema json.RawMessage) int {
	var obj map[string]json.RawMessage
	if json.Unmarshal(schema, &obj) != nil {
		return 0
	}
	if types, ok := obj["types"]; ok {
		var typed map[string]any
		if json.Unmarshal(types, &typed) == nil {
			return len(typed)
		}
	}
	n := 0
	for key := range obj {
		if key != "required" && key != "types" {
			n++
		}
	}
	return n
}

func newClient(allowPrivate bool) *http.Client {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		base = &http.Transport{}
	}
	transport := base.Clone()
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if err := authorizeResolved(ctx, host, allowPrivate); err != nil {
			return nil, err
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(host, port))
	}
	transport.ResponseHeaderTimeout = 10 * time.Second
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func authorizeResolved(ctx context.Context, host string, allowPrivate bool) error {
	if ip := net.ParseIP(host); ip != nil {
		return checkResolved(ip, allowPrivate)
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
	if err != nil || len(ips) == 0 {
		if allowPrivate && (strings.EqualFold(host, "localhost") || strings.EqualFold(host, "demo-consumer")) {
			return nil
		}
		return security.ErrDownstreamURL
	}
	for _, ip := range ips {
		if err := checkResolved(ip.IP, allowPrivate); err != nil {
			return err
		}
	}
	return nil
}

func checkResolved(ip net.IP, allowPrivate bool) error {
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return security.ErrDownstreamURL
	}
	if (ip.IsLoopback() || ip.IsPrivate()) && !allowPrivate {
		return security.ErrDownstreamURL
	}
	return nil
}
