// internal/httpapi/handlers.go
package httpapi

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"

	"training-calculator-backup/internal/model"
	"training-calculator-backup/internal/store"
)

// Handlers holds dependencies for the HTTP handlers.
type Handlers struct {
	store      store.Store
	users      UserStore
	photos     PhotoStore
	photosDir  string
	maxBody    int64
	guard      *LoginGuard
	trustProxy bool
}

func NewHandlers(s store.Store, users UserStore, photos PhotoStore, photosDir string, maxBody int64, trustProxy bool) *Handlers {
	return &Handlers{
		store: s, users: users, photos: photos, photosDir: photosDir, maxBody: maxBody,
		guard: NewLoginGuard(nil), trustProxy: trustProxy,
	}
}

// workoutUpload is the POST /workouts request: a standard or HIIT workout,
// discriminated by Type. It is the only HTTP-specific DTO; everything else
// uses model types directly.
type workoutUpload struct {
	Type                 string               `json:"type"`
	StartedAt            int64                `json:"started_at"`
	EndedAt              int64                `json:"ended_at"`
	DurationSeconds      int64                `json:"duration_seconds"`
	AvgHeartRateBpm      *int                 `json:"avg_heart_rate_bpm,omitempty"`
	MaxHeartRateBpm      *int                 `json:"max_heart_rate_bpm,omitempty"`
	WarmupSeconds        int                  `json:"warmup_seconds"`
	CooldownSeconds      int                  `json:"cooldown_seconds"`
	RoundCount           int                  `json:"round_count"`
	TotalActivitySeconds int                  `json:"total_activity_seconds"`
	TotalRestSeconds     int                  `json:"total_rest_seconds"`
	TemplateName         string               `json:"template_name"`
	Entries              []model.WorkoutEntry `json:"entries"`
	Phases               []model.HiitPhase    `json:"phases"`
	UpdatedAt            int64                `json:"updated_at"`
}

func (h *Handlers) PostWorkout(w http.ResponseWriter, r *http.Request) {
	var up workoutUpload
	if tooLarge, err := decodeJSON(w, r, h.maxBody, &up); err != nil {
		if tooLarge {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request too large")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if up.StartedAt == 0 {
		writeJSONError(w, http.StatusBadRequest, "started_at is required")
		return
	}

	switch up.Type {
	case "standard":
		wo := model.Workout{
			StartedAt:       up.StartedAt,
			EndedAt:         up.EndedAt,
			DurationSeconds: up.DurationSeconds,
			AvgHeartRateBpm: up.AvgHeartRateBpm,
			MaxHeartRateBpm: up.MaxHeartRateBpm,
			Entries:         up.Entries,
			UpdatedAt:       up.UpdatedAt,
		}
		if wo.Entries == nil {
			wo.Entries = []model.WorkoutEntry{}
		}
		if err := h.store.UpsertWorkout(r.Context(), UserFrom(r).ID, wo); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "internal error")
			return
		}
	case "hiit":
		hw := model.HiitWorkout{
			StartedAt:            up.StartedAt,
			EndedAt:              up.EndedAt,
			DurationSeconds:      up.DurationSeconds,
			WarmupSeconds:        up.WarmupSeconds,
			CooldownSeconds:      up.CooldownSeconds,
			RoundCount:           up.RoundCount,
			TotalActivitySeconds: up.TotalActivitySeconds,
			TotalRestSeconds:     up.TotalRestSeconds,
			AvgHeartRateBpm:      up.AvgHeartRateBpm,
			MaxHeartRateBpm:      up.MaxHeartRateBpm,
			TemplateName:         up.TemplateName,
			Phases:               up.Phases,
			UpdatedAt:            up.UpdatedAt,
		}
		if hw.Phases == nil {
			hw.Phases = []model.HiitPhase{}
		}
		if err := h.store.UpsertHiitWorkout(r.Context(), UserFrom(r).ID, hw); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "internal error")
			return
		}
	default:
		writeJSONError(w, http.StatusBadRequest, "unknown workout type")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handlers) GetSync(w http.ResponseWriter, r *http.Request) {
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(syncTransferTimeout)); err != nil {
		slog.Warn("sync write deadline unavailable", "error", err)
	}
	ds, err := h.store.LoadDataset(r.Context(), UserFrom(r).ID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, ds)
}

// Allow slow full-history transfers only after authentication. The server's
// standard header timeout and the decoded dataset size limit still apply.
const syncTransferTimeout = 2 * time.Minute

type syncBody struct {
	io.ReadCloser
	received int64
}

func (b *syncBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.received += int64(n)
	return n, err
}

func (h *Handlers) PostSync(w http.ResponseWriter, r *http.Request) {
	controller := http.NewResponseController(w)
	deadline := time.Now().Add(syncTransferTimeout)
	if err := controller.SetReadDeadline(deadline); err != nil {
		slog.Warn("sync read deadline unavailable", "error", err)
	}
	if err := controller.SetWriteDeadline(deadline.Add(30 * time.Second)); err != nil {
		slog.Warn("sync write deadline unavailable", "error", err)
	}
	body := &syncBody{ReadCloser: r.Body}
	r.Body = body
	var ds model.Dataset
	if tooLarge, err := decodeJSON(w, r, h.maxBody, &ds); err != nil {
		slog.Warn("sync upload incomplete", "received_bytes", body.received, "expected_bytes", r.ContentLength, "error_type", fmt.Sprintf("%T", err))
		if errors.Is(err, os.ErrDeadlineExceeded) {
			writeJSONError(w, http.StatusRequestTimeout, "sync upload timed out")
			return
		}
		if tooLarge {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request too large")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.store.UpsertDataset(r.Context(), UserFrom(r).ID, ds); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handlers) Health(w http.ResponseWriter, r *http.Request) {
	if err := h.store.Ping(r.Context()); err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
