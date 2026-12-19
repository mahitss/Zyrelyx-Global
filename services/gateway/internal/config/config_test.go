package config

import (
	"strings"
	"testing"
)

func setEnv(t *testing.T, values map[string]string) {
	t.Helper()
	keys := []string{
		"APP_ENV",
		"DATABASE_URL",
		"JWT_SECRET",
		"PAYLOAD_ENC_KEY",
		"ALLOWED_ORIGINS",
		"GATEWAY_PORT",
		"PORT",
		"POLICY_ENGINE_URL",
		"CONTROL_API_USER",
		"CONTROL_API_PASSWORD",
		"CONTROL_API_PASS_HASH",
		"CONTROL_API_ROLE",
		"REAPER_INTERVAL_SECONDS",
		"REAPER_STALE_SECONDS",
	}
	for _, key := range keys {
		t.Setenv(key, "")
	}
	for key, value := range values {
		t.Setenv(key, value)
	}
}

func TestLoadDevAllowsMissingSecrets(t *testing.T) {
	setEnv(t, map[string]string{"APP_ENV": "dev"})

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Dev {
		t.Fatal("expected dev mode")
	}
	if cfg.Port != "8080" {
		t.Fatalf("port = %s", cfg.Port)
	}
	if len(cfg.AllowedOrigins) != 1 || cfg.AllowedOrigins[0] != "http://localhost:3000" {
		t.Fatalf("origins = %#v", cfg.AllowedOrigins)
	}
	if cfg.DatabaseURL != "" || cfg.JWTSecret != "" || len(cfg.PayloadKey) != 0 {
		t.Fatal("dev mode stored unexpected secrets")
	}
	if strings.Contains(cfg.String(), "replace-with") {
		t.Fatal("String leaked a secret placeholder")
	}
}

func TestLoadUnsetEnvFailClosed(t *testing.T) {
	setEnv(t, nil)

	_, err := Load()
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	for _, needle := range []string{"APP_ENV", "DATABASE_URL", "JWT_SECRET", "PAYLOAD_ENC_KEY", "ALLOWED_ORIGINS", "CONTROL_API_USER"} {
		if !strings.Contains(msg, needle) {
			t.Errorf("error %q does not mention %s", msg, needle)
		}
	}
}

func TestLoadProductionRequiresSecrets(t *testing.T) {
	setEnv(t, map[string]string{"APP_ENV": "production"})

	_, err := Load()
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	for _, needle := range []string{"DATABASE_URL", "JWT_SECRET", "PAYLOAD_ENC_KEY", "ALLOWED_ORIGINS", "CONTROL_API_USER"} {
		if !strings.Contains(msg, needle) {
			t.Errorf("error %q does not mention %s", msg, needle)
		}
	}
}

func TestLoadProductionRejectsPlaceholderAndWildcard(t *testing.T) {
	setEnv(t, map[string]string{
		"APP_ENV":           "production",
		"DATABASE_URL":      "postgres://suturehook:local-dev-only@localhost:5432/suturehook?sslmode=disable",
		"JWT_SECRET":        "replace-with-at-least-32-random-characters",
		"PAYLOAD_ENC_KEY":   strings.Repeat("ab", 32),
		"ALLOWED_ORIGINS":   "*",
		"GATEWAY_PORT":      "8080",
		"POLICY_ENGINE_URL": "http://policy-engine:8090",
	})

	_, err := Load()
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "JWT_SECRET must not be a placeholder") {
		t.Fatalf("placeholder not rejected: %s", msg)
	}
	if !strings.Contains(msg, "ALLOWED_ORIGINS must not contain *") {
		t.Fatalf("wildcard not rejected: %s", msg)
	}
}

func TestLoadProductionAcceptsExplicitSecrets(t *testing.T) {
	setEnv(t, map[string]string{
		"APP_ENV":              "production",
		"DATABASE_URL":         "postgresql://suturehook:local-dev-only@db.internal:5432/suturehook",
		"JWT_SECRET":           strings.Repeat("j", 32),
		"PAYLOAD_ENC_KEY":      strings.Repeat("ab", 32),
		"ALLOWED_ORIGINS":      "https://console.example.com, http://localhost:3000",
		"GATEWAY_PORT":         "9090",
		"POLICY_ENGINE_URL":    "https://policy.internal:8090",
		"CONTROL_API_USER":     "operator",
		"CONTROL_API_PASSWORD": "production-password",
		"CONTROL_API_ROLE":     "admin",
	})

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Dev {
		t.Fatal("production was treated as dev")
	}
	if cfg.Port != "9090" {
		t.Fatalf("port = %s", cfg.Port)
	}
	if cfg.JWTSecret != strings.Repeat("j", 32) || len(cfg.PayloadKey) != 32 {
		t.Fatal("secrets were not preserved")
	}
	if len(cfg.AllowedOrigins) != 2 {
		t.Fatalf("origins = %#v", cfg.AllowedOrigins)
	}
	if strings.Contains(cfg.String(), strings.Repeat("j", 32)) {
		t.Fatal("String leaked JWT_SECRET")
	}
}

func TestLoadRejectsShortSecretAndBadPort(t *testing.T) {
	setEnv(t, map[string]string{
		"APP_ENV":         "staging",
		"DATABASE_URL":    "mysql://localhost/suturehook",
		"JWT_SECRET":      strings.Repeat("j", 31),
		"PAYLOAD_ENC_KEY": strings.Repeat("ab", 32),
		"ALLOWED_ORIGINS": "https://console.example.com",
		"GATEWAY_PORT":    "70000",
	})

	_, err := Load()
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	for _, needle := range []string{
		"DATABASE_URL must be a postgres URL",
		"JWT_SECRET must be at least 32 characters",
		"GATEWAY_PORT is invalid",
	} {
		if !strings.Contains(msg, needle) {
			t.Errorf("error %q missing %s", msg, needle)
		}
	}
}

func TestLoadUsesPortWhenGatewayPortEmpty(t *testing.T) {
	setEnv(t, map[string]string{
		"APP_ENV": "dev",
		"PORT":    "18082",
	})

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != "18082" {
		t.Fatalf("port = %s", cfg.Port)
	}
}

func TestLoadDevRejectsWildcardOrigin(t *testing.T) {
	setEnv(t, map[string]string{
		"APP_ENV":         "dev",
		"ALLOWED_ORIGINS": "http://localhost:3000,*",
	})

	_, err := Load()
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "ALLOWED_ORIGINS must not contain *") {
		t.Fatalf("error = %v", err)
	}
}
