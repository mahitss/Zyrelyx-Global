package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSessionCookieDevStaysLaxAndProductionIsCrossSite(t *testing.T) {
	secret := []byte(strings.Repeat("j", 32))
	body := `{"username":"operator","password":"local-dev-only"}`

	dev := &Handler{Secret: secret, Dev: true, ControlUser: "operator", ControlPassword: "local-dev-only", ControlRole: "operator"}
	devReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(body))
	devRec := httptest.NewRecorder()
	dev.login(devRec, devReq)
	devCookie := sessionFrom(t, devRec)
	if devCookie.SameSite != http.SameSiteLaxMode || devCookie.Secure || !devCookie.HttpOnly {
		t.Fatalf("dev cookie = %+v", devCookie)
	}

	prod := &Handler{Secret: secret, Dev: false, ControlUser: "operator", ControlPassword: "local-dev-only", ControlRole: "operator"}
	prodReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(body))
	prodRec := httptest.NewRecorder()
	prod.login(prodRec, prodReq)
	prodCookie := sessionFrom(t, prodRec)
	if prodCookie.SameSite != http.SameSiteNoneMode || !prodCookie.Secure || !prodCookie.HttpOnly {
		t.Fatalf("production cookie = %+v", prodCookie)
	}

	logoutRec := httptest.NewRecorder()
	prod.logout(logoutRec, httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil))
	cleared := sessionFrom(t, logoutRec)
	if cleared.SameSite != http.SameSiteNoneMode || !cleared.Secure || cleared.MaxAge >= 0 {
		t.Fatalf("logout cookie = %+v", cleared)
	}
}

func sessionFrom(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "suturehook_session" {
			return cookie
		}
	}
	t.Fatal("session cookie missing")
	return nil
}
