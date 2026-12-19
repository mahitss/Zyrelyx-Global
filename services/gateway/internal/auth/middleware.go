package auth

import (
	"net/http"
	"strings"

	"suturehook/gateway/internal/httpx"
)

const cookieName = "suturehook_session"

// Middleware authenticates /api/* except login and enforces RBAC.
func Middleware(secret []byte, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && (r.URL.Path == "/api/auth/login" || r.URL.Path == "/api/auth/logout") {
			next.ServeHTTP(w, r)
			return
		}
		token := bearer(r)
		if token == "" {
			if cookie, err := r.Cookie(cookieName); err == nil {
				token = cookie.Value
			}
		}
		claims, err := VerifyHS256(secret, token, timeNow())
		if err != nil {
			httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
			return
		}
		if !Allowed(r.Method, r.URL.Path, claims.Role) {
			httpx.JSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
			return
		}
		next.ServeHTTP(w, r.WithContext(WithActor(r.Context(), claims.Subject, claims.Role)))
	})
}

func bearer(r *http.Request) string {
	value := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(value) <= len(prefix) || !strings.EqualFold(value[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(value[len(prefix):])
}
