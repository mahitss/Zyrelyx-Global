package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"strings"
)

// ErrInvalidKey means PAYLOAD_ENC_KEY is not 32 decoded bytes.
var ErrInvalidKey = errors.New("PAYLOAD_ENC_KEY must be 32 bytes encoded as base64 or hex")

// ParseKey accepts 64 hex characters or standard base64 that decodes to 32 bytes.
func ParseKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, ErrInvalidKey
	}
	if len(raw) == 64 && isHex(raw) {
		key, err := hex.DecodeString(raw)
		if err != nil || len(key) != 32 {
			return nil, ErrInvalidKey
		}
		return key, nil
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding} {
		key, err := enc.DecodeString(raw)
		if err == nil && len(key) == 32 {
			return key, nil
		}
	}
	return nil, ErrInvalidKey
}

// Box encrypts and decrypts with AES-256-GCM.
type Box struct {
	key []byte
}

// NewBox copies a 32-byte key. The caller can discard its buffer afterward.
func NewBox(key []byte) (*Box, error) {
	if len(key) != 32 {
		return nil, ErrInvalidKey
	}
	copied := make([]byte, 32)
	copy(copied, key)
	return &Box{key: copied}, nil
}

// Encrypt returns base64(nonce || ciphertext || tag). The nonce is 12 random bytes.
func (b *Box) Encrypt(plaintext []byte) (string, error) {
	gcm, err := b.gcm()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nil, nonce, plaintext, nil)
	out := make([]byte, 0, len(nonce)+len(sealed))
	out = append(out, nonce...)
	out = append(out, sealed...)
	return base64.StdEncoding.EncodeToString(out), nil
}

// Decrypt reverses Encrypt. A wrong key or truncated blob returns an error.
func (b *Box) Decrypt(encoded string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errors.New("ciphertext is not base64")
	}
	gcm, err := b.gcm()
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize()+gcm.Overhead() {
		return nil, errors.New("ciphertext is truncated")
	}
	nonce := raw[:gcm.NonceSize()]
	sealed := raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		return nil, errors.New("ciphertext could not be opened")
	}
	return plain, nil
}

func (b *Box) gcm() (cipher.AEAD, error) {
	block, err := aes.NewCipher(b.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func isHex(value string) bool {
	for _, c := range value {
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'f':
		case c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}
