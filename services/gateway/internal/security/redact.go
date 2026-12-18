package security

import "strings"

const (
	RedactedSecret = "[REDACTED_SECRET]"
	RedactedToken  = "[REDACTED_TOKEN]"
)

var sensitiveKeyParts = []string{
	"password",
	"secret",
	"token",
	"api_key",
	"apikey",
	"authorization",
	"card",
	"cvv",
	"ssn",
	"private_key",
}

// Redact returns a deep copy of v with secrets and PII masked.
// v is not modified.
func Redact(v any) any {
	return redactValue("", v)
}

func redactValue(key string, v any) any {
	if key != "" && sensitiveKey(key) {
		return RedactedSecret
	}
	switch typed := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for childKey, child := range typed {
			out[childKey] = redactValue(childKey, child)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, child := range typed {
			out[i] = redactValue("", child)
		}
		return out
	case string:
		return redactString(typed)
	default:
		return v
	}
}

func sensitiveKey(key string) bool {
	folded := strings.ToLower(key)
	for _, part := range sensitiveKeyParts {
		if strings.Contains(folded, part) {
			return true
		}
	}
	return false
}

func redactString(value string) string {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "bearer ") {
		return RedactedToken
	}
	if strings.HasPrefix(trimmed, "eyJ") && strings.Count(trimmed, ".") >= 2 {
		return RedactedToken
	}
	for _, prefix := range []string{"sk_", "pk_", "ghp_", "xox"} {
		if strings.HasPrefix(trimmed, prefix) {
			return RedactedToken
		}
	}
	if local, domain, ok := splitEmail(trimmed); ok && local != "" {
		return "***@" + domain
	}
	return value
}

func splitEmail(value string) (local, domain string, ok bool) {
	if strings.ContainsAny(value, " \t\r\n") {
		return "", "", false
	}
	at := strings.LastIndex(value, "@")
	if at <= 0 || at != strings.Index(value, "@") || at == len(value)-1 {
		return "", "", false
	}
	domain = value[at+1:]
	dot := strings.LastIndex(domain, ".")
	if dot <= 0 || dot == len(domain)-1 {
		return "", "", false
	}
	return value[:at], domain, true
}
