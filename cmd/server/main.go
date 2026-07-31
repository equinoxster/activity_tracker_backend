// Command server runs the Training Calculator backup API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"training-calculator-backup/internal/auth"
	"training-calculator-backup/internal/config"
	"training-calculator-backup/internal/httpapi"
	"training-calculator-backup/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: parseLevel(cfg.LogLevel)})))

	if err := os.MkdirAll(cfg.PhotosDir, 0o755); err != nil {
		return err
	}

	// Run migrations before serving.
	if err := store.Migrate(cfg.DatabaseURL); err != nil {
		return err
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	pg := store.New(pool)

	// First boot: turn the migration's placeholder admin into a real account.
	needsAdmin, err := pg.NeedsBootstrapAdmin(ctx)
	if err != nil {
		return err
	}
	if needsAdmin {
		if cfg.AdminUsername == "" || cfg.AdminPassword == "" {
			return errors.New("no users exist yet: ADMIN_USERNAME and ADMIN_PASSWORD are required for first boot")
		}
		hash, err := auth.HashPassword(cfg.AdminPassword)
		if err != nil {
			return err
		}
		if err := pg.EnsureBootstrapAdmin(ctx, cfg.AdminUsername, hash); err != nil {
			return err
		}
		slog.Info("bootstrap admin created", "username", cfg.AdminUsername)
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           httpapi.NewRouter(pg, pg, pg, cfg.PhotosDir, cfg.StaticDir, cfg.MaxBodyBytes, cfg.TrustProxy),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Graceful shutdown on SIGINT/SIGTERM.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	errCh := make(chan error, 1)
	go func() {
		if cfg.TLSEnabled() {
			slog.Info("listening (https)", "addr", srv.Addr)
			if err := srv.ListenAndServeTLS(cfg.TLSCertFile, cfg.TLSKeyFile); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
			return
		}
		slog.Info("listening (http)", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-stop:
		slog.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

func parseLevel(s string) slog.Level {
	switch s {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
