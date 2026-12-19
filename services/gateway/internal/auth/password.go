package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
)

// PasswordMatches compares a password with a configured plaintext or sha256 hex hash.
// The compare is over equal-length digests.
func PasswordMatches(password, configuredPlain, configuredHash string) bool {
	sum := sha256.Sum256([]byte(password))
	if configuredHash != "" {
		expected, err := hex.DecodeString(configuredHash)
		if err != nil || len(expected) != sha256.Size {
			return false
		}
		return subtle.ConstantTimeCompare(sum[:], expected) == 1
	}
	want := sha256.Sum256([]byte(configuredPlain))
	return subtle.ConstantTimeCompare(sum[:], want[:]) == 1
}

// UserMatches compares usernames without an early length leak on the digest.
func UserMatches(got, want string) bool {
	a := sha256.Sum256([]byte(got))
	b := sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}
