package auth

import (
	"net/http"
	"strings"
)

// Allowed reports whether role may call method and path.
func Allowed(method, path, role string) bool {
	if !validRole(role) {
		return false
	}
	if method == http.MethodGet && viewerPath(path) {
		return true
	}
	if (role == "operator" || role == "admin") && method == http.MethodPost && operatorPost(path) {
		return true
	}
	if method == http.MethodPost && path == "/api/ws/ticket" {
		return true
	}
	return false
}

func viewerPath(path string) bool {
	switch path {
	case "/api/routes", "/api/events", "/api/events/clusters", "/api/healing-runs", "/api/approvals", "/api/audit-logs", "/api/audit-logs/verify", "/api/auth/me":
		return true
	}
	return strings.HasPrefix(path, "/api/healing-runs/")
}

func operatorPost(path string) bool {
	switch path {
	case "/api/routes", "/api/simulator/send", "/api/ws/ticket":
		return true
	}
	if strings.HasPrefix(path, "/api/events/") && strings.HasSuffix(path, "/heal") {
		return true
	}
	if strings.HasPrefix(path, "/api/approvals/") && strings.HasSuffix(path, "/decision") {
		return true
	}
	if strings.HasPrefix(path, "/api/routes/") && (strings.HasSuffix(path, "/rollback") || strings.HasSuffix(path, "/replay")) {
		return true
	}
	return false
}
