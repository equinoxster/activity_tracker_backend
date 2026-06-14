// internal/httpapi/router.go
package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"training-calculator-backup/internal/store"
)

// NewRouter builds the full HTTP handler: health (open), the protected API
// behind X-Api-Key, and request logging around everything.
func NewRouter(apiKey string, s store.Store, maxBody int64) http.Handler {
	h := NewHandlers(s, maxBody)

	protected := http.NewServeMux()
	protected.HandleFunc("POST /workouts", h.PostWorkout)
	protected.HandleFunc("POST /moves", h.PostMoves)
	protected.HandleFunc("GET /sync", h.GetSync)
	protected.HandleFunc("POST /sync", h.PostSync)

	root := http.NewServeMux()
	root.HandleFunc("GET /health", h.Health)
	root.Handle("/", APIKeyAuth(apiKey, protected))

	return logging(root)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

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
