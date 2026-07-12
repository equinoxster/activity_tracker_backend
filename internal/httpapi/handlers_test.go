package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"training-calculator-backup/internal/model"
)

// fakeStore is an in-memory Store for handler tests.
type fakeStore struct {
	moves        []model.Move
	workouts     []model.Workout
	hiitWorkouts []model.HiitWorkout
	dataset      model.Dataset
	upsertedDS   *model.Dataset
	err          error
}

func (f *fakeStore) UpsertMoves(_ context.Context, _ int64, m []model.Move) error {
	if f.err != nil {
		return f.err
	}
	f.moves = append(f.moves, m...)
	return nil
}
func (f *fakeStore) UpsertWorkout(_ context.Context, _ int64, w model.Workout) error {
	if f.err != nil {
		return f.err
	}
	f.workouts = append(f.workouts, w)
	return nil
}
func (f *fakeStore) UpsertHiitWorkout(_ context.Context, _ int64, w model.HiitWorkout) error {
	if f.err != nil {
		return f.err
	}
	f.hiitWorkouts = append(f.hiitWorkouts, w)
	return nil
}
func (f *fakeStore) UpsertDataset(_ context.Context, _ int64, ds model.Dataset) error {
	if f.err != nil {
		return f.err
	}
	f.upsertedDS = &ds
	return nil
}
func (f *fakeStore) LoadDataset(_ context.Context, _ int64) (model.Dataset, error) {
	return f.dataset, f.err
}
func (f *fakeStore) Ping(_ context.Context) error { return f.err }

func newTestHandlers(fs *fakeStore) *Handlers { return NewHandlers(fs, 1<<20) }

func TestPostWorkout_Standard(t *testing.T) {
	fs := &fakeStore{}
	h := newTestHandlers(fs)
	body := `{"type":"standard","started_at":1000,"ended_at":2000,"duration_seconds":1,
	          "entries":[{"move_name":"Push Up","move_idx":1,"set_no":1,"reps":10,"weight":0,"performed_at":1500}]}`
	req := httptest.NewRequest(http.MethodPost, "/workouts", strings.NewReader(body))
	rec := httptest.NewRecorder()

	h.PostWorkout(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body)
	}
	if len(fs.workouts) != 1 || fs.workouts[0].StartedAt != 1000 {
		t.Fatalf("workout not stored: %+v", fs.workouts)
	}
}

func TestPostWorkout_Hiit(t *testing.T) {
	fs := &fakeStore{}
	h := newTestHandlers(fs)
	body := `{"type":"hiit","started_at":3000,"ended_at":4000,"duration_seconds":1,"template_name":"HIIT",
	          "phases":[{"phase_index":1,"phase_type":"WORK","duration_seconds":30}]}`
	req := httptest.NewRequest(http.MethodPost, "/workouts", strings.NewReader(body))
	rec := httptest.NewRecorder()

	h.PostWorkout(rec, req)

	if rec.Code != http.StatusOK || len(fs.hiitWorkouts) != 1 {
		t.Fatalf("hiit workout not stored: code=%d %+v", rec.Code, fs.hiitWorkouts)
	}
}

func TestPostWorkout_BadInput(t *testing.T) {
	cases := map[string]string{
		"bad json":      `{not json`,
		"missing start": `{"type":"standard"}`,
		"unknown type":  `{"type":"weird","started_at":1}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			fs := &fakeStore{}
			h := newTestHandlers(fs)
			req := httptest.NewRequest(http.MethodPost, "/workouts", strings.NewReader(body))
			rec := httptest.NewRecorder()
			h.PostWorkout(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
		})
	}
}

func TestPostMoves(t *testing.T) {
	fs := &fakeStore{}
	h := newTestHandlers(fs)
	body := `[{"name":"Push Up","movement_height":"UPPER","movement_group":"PUSH","weight_note":"","is_enabled":true},
	          {"name":"Squat","movement_height":"LOWER","movement_group":"LEGS","weight_note":"","is_enabled":true}]`
	req := httptest.NewRequest(http.MethodPost, "/moves", strings.NewReader(body))
	rec := httptest.NewRecorder()

	h.PostMoves(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body)
	}
	if len(fs.moves) != 2 {
		t.Fatalf("moves stored = %d, want 2", len(fs.moves))
	}
}

func TestPostMoves_BadJSON(t *testing.T) {
	fs := &fakeStore{}
	h := newTestHandlers(fs)
	req := httptest.NewRequest(http.MethodPost, "/moves", strings.NewReader(`{"not":"an array"}`))
	rec := httptest.NewRecorder()
	h.PostMoves(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestGetSync(t *testing.T) {
	fs := &fakeStore{dataset: model.Dataset{
		Moves:    []model.Move{{Name: "Push Up", IsEnabled: true}},
		Workouts: []model.Workout{},
	}}
	h := newTestHandlers(fs)
	req := httptest.NewRequest(http.MethodGet, "/sync", nil)
	rec := httptest.NewRecorder()

	h.GetSync(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content-type = %q", ct)
	}
	if !strings.Contains(rec.Body.String(), `"name":"Push Up"`) {
		t.Errorf("body missing move: %s", rec.Body.String())
	}
}

func TestPostSync(t *testing.T) {
	fs := &fakeStore{}
	h := newTestHandlers(fs)
	body := `{"moves":[{"name":"Push Up","is_enabled":true}],"workouts":[],"hiit_workouts":[],
	          "workout_templates":[],"hiit_templates":[]}`
	req := httptest.NewRequest(http.MethodPost, "/sync", strings.NewReader(body))
	rec := httptest.NewRecorder()

	h.PostSync(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body)
	}
	if fs.upsertedDS == nil || len(fs.upsertedDS.Moves) != 1 {
		t.Fatalf("dataset not upserted: %+v", fs.upsertedDS)
	}
}

func TestHealth(t *testing.T) {
	h := newTestHandlers(&fakeStore{})
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	h.Health(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
}

func TestHealth_DBDown(t *testing.T) {
	h := newTestHandlers(&fakeStore{err: context.DeadlineExceeded})
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	h.Health(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
}

func TestPostWorkout_BodyTooLarge(t *testing.T) {
	fs := &fakeStore{}
	h := NewHandlers(fs, 10) // 10-byte body cap
	big := `{"type":"standard","started_at":1000,"entries":[]}` // well over 10 bytes
	req := httptest.NewRequest(http.MethodPost, "/workouts", strings.NewReader(big))
	rec := httptest.NewRecorder()

	h.PostWorkout(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413 (body=%s)", rec.Code, rec.Body)
	}
	if len(fs.workouts) != 0 {
		t.Error("oversized body must not reach the store")
	}
}

func TestRouter_RoutesAndAuth(t *testing.T) {
	fs := &fakeStore{dataset: model.NewEmptyDataset()}
	router := NewRouter("secret", fs, 1<<20)

	// Health is unauthenticated.
	t.Run("health no auth", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("health status = %d", rec.Code)
		}
	})

	// /sync requires the key.
	t.Run("sync needs key", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/sync", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauth sync status = %d, want 401", rec.Code)
		}
	})

	t.Run("sync with key", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/sync", nil)
		req.Header.Set("X-Api-Key", "secret")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("auth sync status = %d, want 200", rec.Code)
		}
	})

	// Wrong method on a known path -> 405.
	t.Run("method not allowed", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/workouts", nil)
		req.Header.Set("X-Api-Key", "secret")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d, want 405", rec.Code)
		}
	})
}
