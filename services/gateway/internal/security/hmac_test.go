package security

import (
	"errors"
	"strings"
	"testing"
)

func TestHMACValidTamperedMissingAndFormat(t *testing.T) {
	secret := []byte("route-signing-secret")
	body := []byte(`{"order_id":"ord_1"}`)
	header := Sign(secret, body)

	if err := Verify(secret, body, header); err != nil {
		t.Fatalf("valid signature: %v", err)
	}
	if err := Verify(secret, []byte(`{"order_id":"ord_2"}`), header); !errors.Is(err, ErrSignatureMismatch) {
		t.Fatalf("tampered body: %v", err)
	}
	if err := Verify(secret, body, ""); !errors.Is(err, ErrSignatureFormat) {
		t.Fatalf("missing header: %v", err)
	}
	if err := Verify(secret, body, "sha1="+strings.Repeat("ab", 32)); !errors.Is(err, ErrSignatureFormat) {
		t.Fatalf("wrong prefix: %v", err)
	}
	if err := Verify(secret, body, "sha256=abcd"); !errors.Is(err, ErrSignatureFormat) {
		t.Fatalf("short mac: %v", err)
	}
	if err := Verify(secret, body, strings.ToUpper(header)); err != nil {
		t.Fatalf("uppercase hex: %v", err)
	}
}
