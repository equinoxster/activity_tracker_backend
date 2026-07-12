// internal/httpapi/handlers.go
package httpapi

import (
	"net/http"

	"training-calculator-backup/internal/model"
	"training-calculator-backup/internal/store"
)

// Handlers holds dependencies for the HTTP handlers.
type Handlers struct {
	store   store.Store
	maxBody int64
}

func NewHandlers(s store.Store, maxBody int64) *Handlers {
	return &Handlers{store: s, maxBody: maxBody}
}

// Temporary single-user scope; the bearer-auth change replaces this with the
// authenticated user from the request context.
const legacyUserID int64 = 1

// workoutUpload is the POST /workouts request: a standard or HIIT workout,
// discriminated by Type. It is the only HTTP-specific DTO; everything else
// uses model types directly.
type workoutUpload struct {
	Type                 string               `json:"type"`
	StartedAt            int64                `json:"started_at"`
	EndedAt              int64                `json:"ended_at"`
	DurationSeconds      int64                `json:"duration_seconds"`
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
			Entries:         up.Entries,
			UpdatedAt:       up.UpdatedAt,
		}
		if wo.Entries == nil {
			wo.Entries = []model.WorkoutEntry{}
		}
		if err := h.store.UpsertWorkout(r.Context(), legacyUserID, wo); err != nil {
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
			TemplateName:         up.TemplateName,
			Phases:               up.Phases,
			UpdatedAt:            up.UpdatedAt,
		}
		if hw.Phases == nil {
			hw.Phases = []model.HiitPhase{}
		}
		if err := h.store.UpsertHiitWorkout(r.Context(), legacyUserID, hw); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "internal error")
			return
		}
	default:
		writeJSONError(w, http.StatusBadRequest, "unknown workout type")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handlers) PostMoves(w http.ResponseWriter, r *http.Request) {
	var moves []model.Move
	if tooLarge, err := decodeJSON(w, r, h.maxBody, &moves); err != nil {
		if tooLarge {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request too large")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid JSON body: expected an array of moves")
		return
	}
	if err := h.store.UpsertMoves(r.Context(), legacyUserID, moves); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handlers) GetSync(w http.ResponseWriter, r *http.Request) {
	ds, err := h.store.LoadDataset(r.Context(), legacyUserID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, ds)
}

func (h *Handlers) PostSync(w http.ResponseWriter, r *http.Request) {
	var ds model.Dataset
	if tooLarge, err := decodeJSON(w, r, h.maxBody, &ds); err != nil {
		if tooLarge {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request too large")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.store.UpsertDataset(r.Context(), legacyUserID, ds); err != nil {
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
