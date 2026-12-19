// Package config loads process configuration and refuses to boot in a non-dev
// environment when required secrets are missing or still set to placeholders.
package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"suturehook/gateway/internal/security"
)

const (
	defaultPort         = "8080"
	defaultDevOrigin    = "http://localhost:3000"
	defaultRateLimitRPS = 10
	defaultBurst        = 20
	minSecretLength     = 32
)

// Config is the validated gateway configuration. String redacts secrets.
type Config struct {
	Env                    string
	Dev                    bool
	Port                   string
	DatabaseURL            string
	JWTSecret              string
	PayloadKey             []byte
	AllowPrivateDownstream bool
	AllowedOrigins         []string
	PolicyEngineURL        string
	LLMProvider            string
	LLMAPIKey              string
	LLMModel               string
	ControlUser            string
	ControlPassword        string
	ControlPassHash        string
	ControlRole            string
	ReaperInterval         time.Duration
	ReaperStale            time.Duration
	RateLimitRPS           float64
	RateLimitBurst         float64
}

// String omits secret values.
func (c Config) String() string {
	return fmt.Sprintf("env=%s port=%s origins=%d database_set=%t payload_key_set=%t policy_engine_set=%t allow_private_downstream=%t control_user_set=%t",
		c.Env, c.Port, len(c.AllowedOrigins), c.DatabaseURL != "", len(c.PayloadKey) == 32, c.PolicyEngineURL != "", c.AllowPrivateDownstream, c.ControlUser != "")
}

// Load reads environment variables. APP_ENV must be set. Only the exact value
// "dev" relaxes secret requirements. Every other value fail-closes.
func Load() (Config, error) {
	env := strings.TrimSpace(os.Getenv("APP_ENV"))
	dev := env == "dev"

	var problems []error
	if env == "" {
		problems = append(problems, errors.New("APP_ENV is required"))
	}

	port, err := parsePort(listenPort(os.Getenv("GATEWAY_PORT"), os.Getenv("PORT")), defaultPort)
	if err != nil {
		problems = append(problems, err)
	}

	policyURL, err := parseOptionalHTTPURL(os.Getenv("POLICY_ENGINE_URL"))
	if err != nil {
		problems = append(problems, err)
	}

	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	jwtSecret := os.Getenv("JWT_SECRET")
	payloadRaw := os.Getenv("PAYLOAD_ENC_KEY")
	var payloadKey []byte
	if strings.TrimSpace(payloadRaw) == "" {
		if !dev {
			problems = append(problems, errors.New("PAYLOAD_ENC_KEY is required"))
		}
	} else {
		if !dev {
			problems = append(problems, validateSecret("PAYLOAD_ENC_KEY", payloadRaw)...)
		}
		key, err := security.ParseKey(payloadRaw)
		if err != nil {
			problems = append(problems, err)
		} else {
			payloadKey = key
		}
	}
	allowPrivate, err := parseBool(os.Getenv("DOWNSTREAM_ALLOW_PRIVATE"))
	if err != nil {
		problems = append(problems, err)
	}
	if !dev {
		if databaseURL == "" {
			problems = append(problems, errors.New("DATABASE_URL is required"))
		} else if !postgresURL(databaseURL) {
			problems = append(problems, errors.New("DATABASE_URL must be a postgres URL"))
		}
		problems = append(problems, validateSecret("JWT_SECRET", jwtSecret)...)
	} else if databaseURL != "" && !postgresURL(databaseURL) {
		problems = append(problems, errors.New("DATABASE_URL must be a postgres URL"))
	}

	origins, err := parseOrigins(os.Getenv("ALLOWED_ORIGINS"), dev)
	if err != nil {
		problems = append(problems, err)
	}

	controlUser := strings.TrimSpace(os.Getenv("CONTROL_API_USER"))
	controlPassword := os.Getenv("CONTROL_API_PASSWORD")
	controlHash := strings.TrimSpace(os.Getenv("CONTROL_API_PASS_HASH"))
	controlRole := strings.TrimSpace(os.Getenv("CONTROL_API_ROLE"))
	if controlRole == "" {
		controlRole = "operator"
	}
	switch controlRole {
	case "viewer", "operator", "admin":
	default:
		problems = append(problems, errors.New("CONTROL_API_ROLE is invalid"))
	}
	if controlHash != "" && !validPassHash(controlHash) {
		problems = append(problems, errors.New("CONTROL_API_PASS_HASH must be a sha256 hex digest"))
	}
	if !dev && (controlUser == "" || (controlPassword == "" && controlHash == "")) {
		problems = append(problems, errors.New("CONTROL_API_USER and CONTROL_API_PASSWORD or CONTROL_API_PASS_HASH are required"))
	}

	reaperInterval, err := parsePositiveSeconds(os.Getenv("REAPER_INTERVAL_SECONDS"), 30)
	if err != nil {
		problems = append(problems, errors.New("REAPER_INTERVAL_SECONDS is invalid"))
	}
	reaperStale, err := parsePositiveSeconds(os.Getenv("REAPER_STALE_SECONDS"), 120)
	if err != nil {
		problems = append(problems, errors.New("REAPER_STALE_SECONDS is invalid"))
	}

	if len(problems) > 0 {
		return Config{}, errors.Join(problems...)
	}

	return Config{
		Env:                    env,
		Dev:                    dev,
		Port:                   port,
		DatabaseURL:            databaseURL,
		JWTSecret:              jwtSecret,
		PayloadKey:             payloadKey,
		AllowPrivateDownstream: allowPrivate,
		AllowedOrigins:         origins,
		PolicyEngineURL:        policyURL,
		LLMProvider:            llmProvider(os.Getenv("LLM_PROVIDER")),
		LLMAPIKey:              llmAPIKey(os.Getenv("LLM_PROVIDER"), os.Getenv("OPENROUTER_API_KEY"), os.Getenv("GEMINI_API_KEY")),
		LLMModel:               strings.TrimSpace(os.Getenv("LLM_MODEL")),
		ControlUser:            controlUser,
		ControlPassword:        controlPassword,
		ControlPassHash:        controlHash,
		ControlRole:            controlRole,
		ReaperInterval:         reaperInterval,
		ReaperStale:            reaperStale,
		RateLimitRPS:           defaultRateLimitRPS,
		RateLimitBurst:         defaultBurst,
	}, nil
}

func llmProvider(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "deterministic":
		return "deterministic"
	case "openrouter":
		return "openrouter"
	case "gemini":
		return "gemini"
	default:
		return "deterministic"
	}
}

func llmAPIKey(provider, openrouter, gemini string) string {
	switch llmProvider(provider) {
	case "openrouter":
		return strings.TrimSpace(openrouter)
	case "gemini":
		return strings.TrimSpace(gemini)
	default:
		return ""
	}
}

func parseBool(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "false", "0", "no":
		return false, nil
	case "true", "1", "yes":
		return true, nil
	default:
		return false, errors.New("DOWNSTREAM_ALLOW_PRIVATE is invalid")
	}
}

func parsePositiveSeconds(raw string, fallback int) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Duration(fallback) * time.Second, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0, errors.New("invalid seconds")
	}
	return time.Duration(n) * time.Second, nil
}

func listenPort(primary, renderPort string) string {
	if strings.TrimSpace(primary) != "" {
		return primary
	}
	return renderPort
}

func parsePort(raw, fallback string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 65535 {
		return "", errors.New("GATEWAY_PORT is invalid")
	}
	return strconv.Itoa(n), nil
}

func postgresURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "postgres" || u.Scheme == "postgresql"
}

func validateSecret(name, value string) []error {
	if strings.TrimSpace(value) == "" {
		return []error{fmt.Errorf("%s is required", name)}
	}
	var problems []error
	if len(value) < minSecretLength {
		problems = append(problems, fmt.Errorf("%s must be at least %d characters", name, minSecretLength))
	}
	if strings.TrimSpace(value) != value || strings.ContainsAny(value, " \t\r\n") {
		problems = append(problems, fmt.Errorf("%s must not contain whitespace", name))
	}
	if isPlaceholder(value) {
		problems = append(problems, fmt.Errorf("%s must not be a placeholder", name))
	}
	return problems
}

func isPlaceholder(value string) bool {
	folded := strings.ToLower(strings.TrimSpace(value))
	for _, needle := range []string{
		"replace-with",
		"changeme",
		"change-me",
		"your-secret",
		"dev-secret",
		"placeholder",
	} {
		if strings.Contains(folded, needle) {
			return true
		}
	}
	return false
}

func parseOrigins(raw string, dev bool) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		if dev {
			return []string{defaultDevOrigin}, nil
		}
		return nil, errors.New("ALLOWED_ORIGINS is required")
	}
	parts := strings.Split(raw, ",")
	origins := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, errors.New("ALLOWED_ORIGINS contains an empty origin")
		}
		if part == "*" || strings.Contains(part, "*") {
			return nil, errors.New("ALLOWED_ORIGINS must not contain *")
		}
		origin, err := normalizeOrigin(part)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[origin]; ok {
			continue
		}
		seen[origin] = struct{}{}
		origins = append(origins, origin)
	}
	if len(origins) == 0 {
		return nil, errors.New("ALLOWED_ORIGINS is required")
	}
	return origins, nil
}

func normalizeOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("ALLOWED_ORIGINS contains an invalid origin %q", raw)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", fmt.Errorf("ALLOWED_ORIGINS contains an invalid origin %q", raw)
	}
	return u.Scheme + "://" + u.Host, nil
}

func validPassHash(raw string) bool {
	if len(raw) != hex.EncodedLen(32) {
		return false
	}
	_, err := hex.DecodeString(raw)
	return err == nil
}

func parseOptionalHTTPURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("POLICY_ENGINE_URL must be an absolute http(s) URL")
	}
	return raw, nil
}
