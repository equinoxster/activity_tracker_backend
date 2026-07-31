package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

// Config holds all runtime configuration, sourced from environment variables.
type Config struct {
	DatabaseURL   string
	Port          string
	MaxBodyBytes  int64
	LogLevel      string
	TLSCertFile   string
	TLSKeyFile    string
	StaticDir     string
	PhotosDir     string
	AdminUsername string
	AdminPassword string
	TrustProxy    bool
}

// Load reads and validates configuration from the environment.
// It fails fast if a required variable is missing or malformed.
func Load() (*Config, error) {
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

	photosDir := os.Getenv("PHOTOS_DIR")
	if photosDir == "" {
		return nil, errors.New("PHOTOS_DIR is required")
	}

	certFile := os.Getenv("TLS_CERT_FILE")
	keyFile := os.Getenv("TLS_KEY_FILE")
	if (certFile == "") != (keyFile == "") {
		return nil, errors.New("TLS_CERT_FILE and TLS_KEY_FILE must be set together")
	}

	return &Config{
		DatabaseURL:   dbURL,
		Port:          getenvDefault("PORT", "8080"),
		MaxBodyBytes:  maxBody,
		LogLevel:      getenvDefault("LOG_LEVEL", "info"),
		TLSCertFile:   certFile,
		TLSKeyFile:    keyFile,
		StaticDir:     os.Getenv("STATIC_DIR"),
		PhotosDir:     photosDir,
		TrustProxy:    os.Getenv("TRUST_PROXY") == "1" || os.Getenv("TRUST_PROXY") == "true",
		AdminUsername: os.Getenv("ADMIN_USERNAME"),
		AdminPassword: os.Getenv("ADMIN_PASSWORD"),
	}, nil
}

// TLSEnabled reports whether the server should serve HTTPS.
func (c *Config) TLSEnabled() bool { return c.TLSCertFile != "" && c.TLSKeyFile != "" }

func getenvDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
