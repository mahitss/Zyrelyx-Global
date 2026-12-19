package api

import (
	"encoding/json"
	"net/http"
	"time"

	"suturehook/gateway/internal/auth"
	"suturehook/gateway/internal/httpx"
)

func sessionCookie(value string, dev bool, maxAge int) *http.Cookie {
	cookie := &http.Cookie{
		Name: "suturehook_session", Value: value, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: false, MaxAge: maxAge,
	}
	if !dev {
		cookie.SameSite = http.SameSiteNoneMode
		cookie.Secure = true
	}
	return cookie
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	if len(h.Secret) == 0 || h.ControlUser == "" || (h.ControlPassword == "" && h.ControlPassHash == "") {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "auth_unconfigured"})
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAPIBody)).Decode(&req); err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}
	userOK := auth.UserMatches(req.Username, h.ControlUser)
	passOK := auth.PasswordMatches(req.Password, h.ControlPassword, h.ControlPassHash)
	if !userOK || !passOK {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_credentials"})
		return
	}
	role := h.ControlRole
	if role == "" {
		role = "operator"
	}
	token, err := auth.SignHS256(h.Secret, h.ControlUser, role, time.Now().UTC())
	if err != nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "auth_unconfigured"})
		return
	}
	http.SetCookie(w, sessionCookie(token, h.Dev, 0))
	httpx.JSON(w, http.StatusOK, map[string]string{"token": token, "sub": h.ControlUser, "role": role})
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, sessionCookie("", h.Dev, -1))
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "signed_out"})
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]string{"sub": auth.Subject(r.Context()), "role": auth.Role(r.Context())})
}

func (h *Handler) wsTicket(w http.ResponseWriter, r *http.Request) {
	if h.Tickets == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ws_unconfigured"})
		return
	}
	value, _ := h.Tickets.Issue(auth.Subject(r.Context()), auth.Role(r.Context()))
	if value == "" {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ticket_unavailable"})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ticket": value, "expires_in": 30})
}

func (h *Handler) simulate(w http.ResponseWriter, r *http.Request) {
	if h.Simulator == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"error": "simulator_unconfigured"})
		return
	}
	var req struct {
		RouteSlug string `json:"route_slug"`
		Scenario  string `json:"scenario"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAPIBody)).Decode(&req); err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}
	result, err := h.Simulator.Send(r.Context(), req.RouteSlug, req.Scenario)
	if err != nil {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "simulator_failed"})
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}
