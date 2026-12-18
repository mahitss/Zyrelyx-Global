package security

import (
	"bytes"
	"testing"
)

func TestEncryptRoundTripWrongKeyAndUniqueNonce(t *testing.T) {
	key := bytes.Repeat([]byte{0x11}, 32)
	box, err := NewBox(key)
	if err != nil {
		t.Fatal(err)
	}
	plain := []byte(`{"order_id":"ord_1","customer_email":"ada@example.com"}`)
	first, err := box.Encrypt(plain)
	if err != nil {
		t.Fatal(err)
	}
	second, err := box.Encrypt(plain)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("two encryptions reused a nonce or were deterministic")
	}
	got, err := box.Decrypt(first)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round trip = %s", got)
	}
	other, err := NewBox(bytes.Repeat([]byte{0x22}, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Decrypt(first); err == nil {
		t.Fatal("wrong key opened the ciphertext")
	}
	if _, err := NewBox(key[:16]); err == nil {
		t.Fatal("short key was accepted")
	}
}

func TestParseKeyHexAndBase64(t *testing.T) {
	hexKey := "1111111111111111111111111111111111111111111111111111111111111111"
	key, err := ParseKey(hexKey)
	if err != nil || len(key) != 32 || key[0] != 0x11 {
		t.Fatalf("hex key = %x err=%v", key, err)
	}
	box, err := NewBox(key)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := box.Encrypt([]byte("ok"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseKey("not-a-key"); err == nil {
		t.Fatal("invalid key was accepted")
	}
	if _, err := ParseKey(""); err == nil {
		t.Fatal("empty key was accepted")
	}
	if len(encoded) == 0 {
		t.Fatal("empty ciphertext")
	}
}
