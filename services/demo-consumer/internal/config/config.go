// Package config loads the demo consumer listen port.
package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

const defaultPort = "8081"

// Config is the consumer process configuration.
type Config struct {
	Port string
}

// Load reads CONSUMER_PORT. An empty value defaults to 8081. An invalid value fails.
func Load() (Config, error) {
	raw := strings.TrimSpace(os.Getenv("CONSUMER_PORT"))
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("PORT"))
	}
	if raw == "" {
		raw = defaultPort
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 65535 {
		return Config{}, errors.New("CONSUMER_PORT is invalid")
	}
	return Config{Port: strconv.Itoa(n)}, nil
}
