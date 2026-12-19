package auth

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func TestJWTValidExpiredTamperedAndNone(t *testing.T) {
	secret := []byte(strings.Repeat("j", 32))
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	token, err := SignHS256(secret, "ada", "operator", now)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := VerifyHS256(secret, token, now.Add(time.Minute))
	if err != nil || claims.Subject != "ada" || claims.Role != "operator" {
		t.Fatalf("claims = %#v err=%v", claims, err)
	}
	if _, err := VerifyHS256(secret, token, now.Add(13*time.Hour)); err == nil {
		t.Fatal("expired token was accepted")
	}
	tampered := token[:len(token)-2] + "aa"
	if _, err := VerifyHS256(secret, tampered, now); err == nil {
		t.Fatal("tampered token was accepted")
	}
	none := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`)) + "." +
		base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"ada","role":"admin","iat":1,"exp":9999999999}`)) + "."
	if _, err := VerifyHS256(secret, none, now); err == nil {
		t.Fatal("alg none was accepted")
	}
	if _, err := VerifyHS256([]byte("other-secret-other-secret-other"), token, now); err == nil {
		t.Fatal("wrong secret was accepted")
	}
}
