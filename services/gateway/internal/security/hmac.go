package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

const signaturePrefix = "sha256="

var (
	// ErrSignatureFormat means the header is missing or not sha256=<hex>.
	ErrSignatureFormat = errors.New("signature format is invalid")
	// ErrSignatureMismatch means the MAC does not match.
	ErrSignatureMismatch = errors.New("signature mismatch")
)

// Sign returns the X-SutureHook-Signature value for body using secret.
func Sign(secret, body []byte) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(body)
	return signaturePrefix + hex.EncodeToString(mac.Sum(nil))
}

// Verify checks X-SutureHook-Signature. Comparison uses hmac.Equal.
func Verify(secret, body []byte, header string) error {
	if len(header) <= len(signaturePrefix) || !strings.EqualFold(header[:len(signaturePrefix)], signaturePrefix) {
		return ErrSignatureFormat
	}
	presented, err := hex.DecodeString(header[len(signaturePrefix):])
	if err != nil || len(presented) != sha256.Size {
		return ErrSignatureFormat
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(body)
	if !hmac.Equal(presented, mac.Sum(nil)) {
		return ErrSignatureMismatch
	}
	return nil
}

// HashSecret is the SHA-256 hex digest stored in routes.upstream_secret_hash.
func HashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}
