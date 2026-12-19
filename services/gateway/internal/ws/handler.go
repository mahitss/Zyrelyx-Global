package ws

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"suturehook/gateway/internal/auth"
	"suturehook/gateway/internal/httpx"
)

// Handler serves GET /ws/events.
type Handler struct {
	Hub     *Hub
	Tickets *Tickets
	Secret  []byte
	Origins map[string]struct{}
}

// ServeHTTP upgrades an authenticated socket and writes hub events until disconnect.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if _, ok := h.Origins[origin]; !ok {
		httpx.JSON(w, http.StatusForbidden, map[string]string{"error": "origin_rejected"})
		return
	}
	subject, role, ok := h.authenticate(r)
	if !ok {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}
	_ = subject
	_ = role
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	ctx = conn.CloseRead(ctx)
	id, events := h.Hub.subscribe(cancel)
	defer h.Hub.unsubscribe(id)
	for {
		select {
		case <-ctx.Done():
			return
		case ev, open := <-events:
			if !open {
				return
			}
			writeCtx, writeCancel := context.WithTimeout(ctx, 5*time.Second)
			err := conn.Write(writeCtx, websocket.MessageText, mustJSON(ev))
			writeCancel()
			if err != nil {
				return
			}
		}
	}
}

func (h *Handler) authenticate(r *http.Request) (string, string, bool) {
	if ticket := r.URL.Query().Get("ticket"); ticket != "" {
		if h.Tickets == nil {
			return "", "", false
		}
		return h.Tickets.Consume(ticket)
	}
	token := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(token) <= len(prefix) || !strings.EqualFold(token[:len(prefix)], prefix) {
		return "", "", false
	}
	claims, err := auth.VerifyHS256(h.Secret, strings.TrimSpace(token[len(prefix):]), time.Now().UTC())
	if err != nil {
		return "", "", false
	}
	return claims.Subject, claims.Role, true
}

func mustJSON(ev Event) []byte {
	raw, err := jsonMarshal(ev)
	if err != nil {
		return []byte(`{"type":"error"}`)
	}
	return raw
}
