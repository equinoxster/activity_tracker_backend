package config

import "testing"

func TestLoad_RequiresAPIKey(t *testing.T) {
	t.Setenv("BACKUP_API_KEY", "")
	t.Setenv("DATABASE_URL", "postgres://x")
	if _, err := Load(); err == nil {
		t.Fatal("expected error when BACKUP_API_KEY is missing")
	}
}

func TestLoad_RequiresDatabaseURL(t *testing.T) {
	t.Setenv("BACKUP_API_KEY", "k")
	t.Setenv("DATABASE_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected error when DATABASE_URL is missing")
	}
}

func TestLoad_Defaults(t *testing.T) {
	t.Setenv("BACKUP_API_KEY", "k")
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("PORT", "")
	t.Setenv("MAX_BODY_BYTES", "")
	t.Setenv("LOG_LEVEL", "")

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
}

func TestLoad_InvalidMaxBodyBytes(t *testing.T) {
	t.Setenv("BACKUP_API_KEY", "k")
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("MAX_BODY_BYTES", "not-a-number")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for invalid MAX_BODY_BYTES")
	}
}
