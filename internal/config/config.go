package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

// Config holds all runtime configuration, sourced from environment variables.
type Config struct {
	APIKey       string
	DatabaseURL  string
	Port         string
	MaxBodyBytes int64
	LogLevel     string
}

// Load reads and validates configuration from the environment.
// It fails fast if a required variable is missing or malformed.
func Load() (*Config, error) {
	apiKey := os.Getenv("BACKUP_API_KEY")
	if apiKey == "" {
		return nil, errors.New("BACKUP_API_KEY is required")
	}
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return nil, errors.New("DATABASE_URL is required")
	}

	maxBody := int64(16 << 20) // 16 MiB
	if v := os.Getenv("MAX_BODY_BYTES"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("invalid MAX_BODY_BYTES %q: must be a positive integer", v)
		}
		maxBody = n
	}

	return &Config{
		APIKey:       apiKey,
		DatabaseURL:  dbURL,
		Port:         getenvDefault("PORT", "8080"),
		MaxBodyBytes: maxBody,
		LogLevel:     getenvDefault("LOG_LEVEL", "info"),
	}, nil
}

func getenvDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
