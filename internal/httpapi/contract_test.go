package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"training-calculator-backup/internal/model"
	"training-calculator-backup/internal/store"
)

func TestContract_PushThenPull(t *testing.T) {
	ctx := context.Background()
	container, err := tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("training"),
		tcpostgres.WithUsername("test"),
		tcpostgres.WithPassword("test"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(60*time.Second)),
	)
	require.NoError(t, err)
	defer func() { _ = container.Terminate(ctx) }()

	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	require.NoError(t, store.Migrate(dsn))

	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	defer pool.Close()

	srv := httptest.NewServer(NewRouter("secret", store.New(pool), 16<<20))
	defer srv.Close()

	// The literal full-dataset document the app's pushAllDataToServer emits.
	const push = `{
	  "moves":[{"name":"Push Up","movement_height":"UPPER","movement_group":"PUSH","weight_note":"BW","is_enabled":true,"laterality":"UNILATERAL"}],
	  "workout_templates":[{"name":"A Day","created_at":1717000000000,
	     "entries":[{"move_name":"Push Up","move_idx":1,"set_no":1,"reps":12,"weight":0.0}]}],
	  "hiit_templates":[{"name":"Morning HIIT","warmup_seconds":30,"cooldown_seconds":60,"created_at":1717000000000,
	     "rounds":[{"round_index":1,"move_name":"Push Up","activity_seconds":30,"rest_seconds":15}]}],
	  "workouts":[{"started_at":1717000000000,"ended_at":1717000300000,"duration_seconds":300,
	     "entries":[{"move_name":"Push Up","move_idx":1,"set_no":1,"reps":12,"weight":20.5,"performed_at":1717000050000,"side":"LEFT"}]}],
	  "hiit_workouts":[{"started_at":1717001000000,"ended_at":1717001300000,"duration_seconds":300,
	     "warmup_seconds":30,"cooldown_seconds":60,"round_count":1,"total_activity_seconds":30,"total_rest_seconds":15,
	     "template_name":"Morning HIIT",
	     "phases":[{"phase_index":1,"phase_type":"WARMUP","duration_seconds":30},
	               {"phase_index":2,"phase_type":"WORK","round_index":1,"move_name":"Push Up","duration_seconds":30}]}]
	}`

	// POST /sync
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/sync", strings.NewReader(push))
	req.Header.Set("X-Api-Key", "secret")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()

	// GET /sync
	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/sync", nil)
	req.Header.Set("X-Api-Key", "secret")
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	var got model.Dataset
	require.NoError(t, json.Unmarshal(body, &got))
	require.Len(t, got.Moves, 1)
	require.Equal(t, "Push Up", got.Moves[0].Name)
	require.Len(t, got.WorkoutTemplates, 1)
	require.Len(t, got.HiitTemplates, 1)
	require.Equal(t, "UNILATERAL", got.Moves[0].Laterality)
	require.Len(t, got.Workouts, 1)
	require.Equal(t, 20.5, got.Workouts[0].Entries[0].Weight)
	require.Equal(t, "LEFT", got.Workouts[0].Entries[0].Side)
	require.Len(t, got.HiitWorkouts, 1)
	require.Nil(t, got.HiitWorkouts[0].Phases[0].RoundIndex)  // warmup
	require.NotNil(t, got.HiitWorkouts[0].Phases[1].MoveName) // work
	// /sync output must not carry a per-workout type field.
	require.NotContains(t, string(body), `"type"`)
}
