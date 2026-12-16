// internal/httpapi/router.go
package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"training-calculator-backup/internal/store"
)

// NewRouter builds the full HTTP handler: the /api tree (login + health open,
// the rest behind bearer auth, /api/admin additionally behind the admin role)
// and the SPA static fallback for everything else.
func NewRouter(s store.Store, users UserStore, photos PhotoStore, photosDir, staticDir string, maxBody int64, trustProxy bool) http.Handler {
	h := NewHandlers(s, users, photos, photosDir, maxBody, trustProxy)

	protected := http.NewServeMux()
	protected.HandleFunc("POST /api/auth/logout", h.Logout)
	protected.HandleFunc("GET /api/auth/me", h.Me)
	protected.HandleFunc("POST /api/workouts", h.PostWorkout)
	protected.HandleFunc("GET /api/sync", h.GetSync)
	protected.HandleFunc("POST /api/sync", h.PostSync)
	protected.HandleFunc("POST /api/photos", h.PostPhoto)
	protected.HandleFunc("GET /api/photos", h.ListPhotos)
	protected.HandleFunc("GET /api/photos/{id}", h.GetPhoto)
	protected.HandleFunc("DELETE /api/photos/{id}", h.DeletePhoto)

	admin := http.NewServeMux()
	admin.HandleFunc("GET /api/admin/users", h.AdminListUsers)
	admin.HandleFunc("POST /api/admin/users", h.AdminCreateUser)
	admin.HandleFunc("PATCH /api/admin/users/{id}", h.AdminPatchUser)
	admin.HandleFunc("DELETE /api/admin/users/{id}", h.AdminDeleteUser)
	admin.HandleFunc("GET /api/admin/users/{id}/sync", h.AdminGetUserData)
	admin.HandleFunc("GET /api/admin/login-attempts", h.AdminLoginAttempts)
	protected.Handle("/api/admin/", RequireAdmin(admin))

	root := http.NewServeMux()
	root.HandleFunc("GET /api/health", h.Health)
	root.HandleFunc("POST /api/auth/login", h.Login)
	root.Handle("/api/", BearerAuth(users, protected))
	root.Handle("/", spaHandler(staticDir))

	return logging(root)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		slog.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}
