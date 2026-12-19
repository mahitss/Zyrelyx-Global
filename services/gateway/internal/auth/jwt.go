// Package auth signs and verifies control-plane JWTs and enforces RBAC.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const tokenTTL = 12 * time.Hour

var (
	// ErrUnauthenticated means the token is missing or invalid.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrForbidden means the role cannot call this route.
	ErrForbidden = errors.New("forbidden")
)

// Claims are the control-plane identity.
type Claims struct {
	Subject string
	Role    string
	Issued  time.Time
	Expires time.Time
}

// SignHS256 creates a compact JWT. Only HS256 is produced.
func SignHS256(secret []byte, subject, role string, now time.Time) (string, error) {
	if len(secret) == 0 || subject == "" || !validRole(role) {
		return "", ErrUnauthenticated
	}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload, err := json.Marshal(map[string]any{
		"sub":  subject,
		"role": role,
		"iat":  now.Unix(),
		"exp":  now.Add(tokenTTL).Unix(),
	})
	if err != nil {
		return "", err
	}
	body := header + "." + base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(body))
	return body + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// VerifyHS256 rejects none, a bad signature, a bad time window, and an unknown role.
func VerifyHS256(secret []byte, token string, now time.Time) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || len(secret) == 0 {
		return Claims{}, ErrUnauthenticated
	}
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, ErrUnauthenticated
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(headerJSON, &header); err != nil || header.Alg != "HS256" {
		return Claims{}, ErrUnauthenticated
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Claims{}, ErrUnauthenticated
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(parts[0] + "." + parts[1]))
	expected := mac.Sum(nil)
	if !hmac.Equal(sig, expected) {
		return Claims{}, ErrUnauthenticated
	}
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, ErrUnauthenticated
	}
	var payload struct {
		Sub  string `json:"sub"`
		Role string `json:"role"`
		Iat  int64  `json:"iat"`
		Exp  int64  `json:"exp"`
	}
	if err := json.Unmarshal(payloadJSON, &payload); err != nil {
		return Claims{}, ErrUnauthenticated
	}
	if payload.Sub == "" || !validRole(payload.Role) || payload.Exp == 0 || payload.Iat == 0 {
		return Claims{}, ErrUnauthenticated
	}
	issued := time.Unix(payload.Iat, 0)
	expires := time.Unix(payload.Exp, 0)
	if expires.Before(now) || issued.After(now.Add(time.Minute)) {
		return Claims{}, ErrUnauthenticated
	}
	return Claims{Subject: payload.Sub, Role: payload.Role, Issued: issued, Expires: expires}, nil
}

func validRole(role string) bool {
	switch role {
	case "viewer", "operator", "admin":
		return true
	default:
		return false
	}
}
