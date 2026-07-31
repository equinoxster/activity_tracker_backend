package config

import "testing"

func TestLoad_RequiresDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected error when DATABASE_URL is missing")
	}
}

func TestLoad_RequiresPhotosDir(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("PHOTOS_DIR", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected error when PHOTOS_DIR is missing")
	}
}

func TestLoad_Defaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("PHOTOS_DIR", "/photos")
	t.Setenv("PORT", "")
	t.Setenv("MAX_BODY_BYTES", "")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("TLS_CERT_FILE", "")
	t.Setenv("TLS_KEY_FILE", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != "8080" {
		t.Errorf("Port = %q, want 8080", cfg.Port)
	}
	if cfg.MaxBodyBytes != 16<<20 {
		t.Errorf("MaxBodyBytes = %d, want %d", cfg.MaxBodyBytes, 16<<20)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want info", cfg.LogLevel)
	}
	if cfg.TLSEnabled() {
		t.Error("TLS must be off when no cert env is set")
	}
}

func TestLoad_InvalidMaxBodyBytes(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("PHOTOS_DIR", "/photos")
	t.Setenv("MAX_BODY_BYTES", "not-a-number")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for invalid MAX_BODY_BYTES")
	}
}

func TestLoad_TLSPairMustBeComplete(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("PHOTOS_DIR", "/photos")
	t.Setenv("TLS_CERT_FILE", "/certs/cert.pem")
	t.Setenv("TLS_KEY_FILE", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected error when only one TLS env var is set")
	}

	t.Setenv("TLS_KEY_FILE", "/certs/key.pem")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error with complete pair: %v", err)
	}
	if !cfg.TLSEnabled() {
		t.Error("TLS must be on with a complete cert pair")
	}
}
