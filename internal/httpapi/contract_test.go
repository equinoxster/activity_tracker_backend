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

	"training-calculator-backup/internal/auth"
	"training-calculator-backup/internal/model"
	"training-calculator-backup/internal/store"
)

// createAndLogin provisions a real user in the store and logs in over HTTP.
func createAndLogin(t *testing.T, pg *store.PG, srvURL, username, password string) string {
	t.Helper()
	hash, err := auth.HashPassword(password)
	require.NoError(t, err)
	_, err = pg.CreateUser(context.Background(), username, hash, "user")
	require.NoError(t, err)
	resp, err := http.Post(srvURL+"/api/auth/login", "application/json",
		strings.NewReader(`{"username":"`+username+`","password":"`+password+`"}`))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var body map[string]string
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	return body["token"]
}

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

	pg := store.New(pool)
	srv := httptest.NewServer(NewRouter(pg, pg, pg, t.TempDir(), "", 16<<20, false))
	defer srv.Close()
	token := createAndLogin(t, pg, srv.URL, "contract1", "pw")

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
	               {"phase_index":2,"phase_type":"WORK","round_index":1,"move_name":"Push Up","duration_seconds":30}]}],
	  "body_weights":[{"date":"2026-07-10","grams":84600,"updated_at":1717000000000}],
	  "run_workouts":[{"started_at":1717002000000,"ended_at":1717003800000,"activity_type":"running","route_tag":"lake loop","distance_m":5210.4,"duration_s":1712,"avg_pace_s_per_km":328.6,"max_speed_mps":4.9,"splits":[{"km":1,"seconds":331}],"points":[[60.1699,24.9384,1717002000000],[60.171,24.94,1717002060000]]}]
	}`

	// POST /api/sync
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/sync", strings.NewReader(push))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()

	// GET /api/sync
	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/api/sync", nil)
	req.Header.Set("Authorization", "Bearer "+token)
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
	require.Len(t, got.BodyWeights, 1)
	require.Equal(t, "2026-07-10", got.BodyWeights[0].Date)
	require.Equal(t, int64(84600), got.BodyWeights[0].Grams)
	require.Equal(t, int64(1717000000000), got.BodyWeights[0].UpdatedAt)
	require.Len(t, got.RunWorkouts, 1)
	require.Equal(t, "running", got.RunWorkouts[0].ActivityType)
	require.Equal(t, "lake loop", got.RunWorkouts[0].RouteTag)
	require.Equal(t, int64(1712), got.RunWorkouts[0].DurationS)
	require.NotNil(t, got.RunWorkouts[0].AvgPaceSPerKm)
	require.JSONEq(t, `[[60.1699,24.9384,1717002000000],[60.171,24.94,1717002060000]]`, string(got.RunWorkouts[0].Points))
	require.JSONEq(t, `[{"km":1,"seconds":331}]`, string(got.RunWorkouts[0].Splits))
	// /sync output must not carry a per-workout type field.
	require.NotContains(t, string(body), `"type"`)
}

func TestContract_V2LWWAndTombstones(t *testing.T) {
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

	pg := store.New(pool)
	srv := httptest.NewServer(NewRouter(pg, pg, pg, t.TempDir(), "", 16<<20, false))
	defer srv.Close()
	token := createAndLogin(t, pg, srv.URL, "contract2", "pw")
	otherToken := createAndLogin(t, pg, srv.URL, "bystander", "pw")

	post := func(path, body string) *http.Response {
		req, err := http.NewRequest(http.MethodPost, srv.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		return resp
	}
	pull := func() model.Dataset {
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/sync", nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var ds model.Dataset
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&ds))
		return ds
	}

	// Device A pushes v2 data including a regime.
	respA := post("/api/sync", `{
	  "moves":[{"name":"Squat","movement_height":"LOWER","movement_group":"LEGS","weight_note":"",
	            "is_enabled":true,"laterality":"BILATERAL","tracking_mode":"WEIGHT","updated_at":100}],
	  "workouts":[{"started_at":1000,"ended_at":2000,"duration_seconds":1,"updated_at":100,
	               "entries":[{"move_name":"Squat","move_idx":1,"set_no":1,"reps":5,"weight":100.0,
	                           "performed_at":1500,"side":"BOTH","duration_seconds":0}]}],
	  "regime_templates":[{"name":"Block","total_loops":4,"loop_gap_days":2,"created_at":1,"updated_at":100,"slots":[]}],
	  "active_regime":{"name":"Block","status":"ACTIVE","current_loop":1,"updated_at":100,"slots":[],"log":[]},
	  "tombstones":[]
	}`)
	require.Equal(t, http.StatusOK, respA.StatusCode)
	respA.Body.Close()

	// Device B edits the workout (newer) and deletes the move (tombstone newer than move).
	respB := post("/api/sync", `{
	  "workouts":[{"started_at":1000,"ended_at":2000,"duration_seconds":1,"updated_at":200,
	               "entries":[{"move_name":"Squat","move_idx":1,"set_no":1,"reps":8,"weight":100.0,
	                           "performed_at":1500,"side":"BOTH","duration_seconds":0}]}],
	  "active_regime":{"name":"Block","status":"ACTIVE","current_loop":2,"updated_at":200,"slots":[],"log":[]},
	  "tombstones":[{"entity":"move","key":"squat","deleted_at":150}]
	}`)
	require.Equal(t, http.StatusOK, respB.StatusCode)
	respB.Body.Close()

	ds := pull()
	require.Empty(t, ds.Moves, "tombstone must delete the older move")
	require.Len(t, ds.Workouts, 1)
	require.Equal(t, 8, ds.Workouts[0].Entries[0].Reps, "newer edit must win")
	require.Len(t, ds.RegimeTemplates, 1)
	require.NotNil(t, ds.ActiveRegime)
	require.Contains(t, string(ds.ActiveRegime.Raw), `"current_loop":2`)
	require.Len(t, ds.Tombstones, 1)

	// A stale push (device A, older timestamps) changes nothing.
	respC := post("/api/sync", `{
	  "moves":[{"name":"Squat","movement_height":"LOWER","movement_group":"LEGS","weight_note":"",
	            "is_enabled":true,"laterality":"BILATERAL","tracking_mode":"WEIGHT","updated_at":100}],
	  "workouts":[{"started_at":1000,"ended_at":2000,"duration_seconds":1,"updated_at":100,
	               "entries":[{"move_name":"Squat","move_idx":1,"set_no":1,"reps":5,"weight":100.0,
	                           "performed_at":1500,"side":"BOTH","duration_seconds":0}]}]
	}`)
	require.Equal(t, http.StatusOK, respC.StatusCode)
	respC.Body.Close()

	ds = pull()
	require.Empty(t, ds.Moves)
	require.Equal(t, 8, ds.Workouts[0].Entries[0].Reps)

	// Single-workout endpoint carries updated_at through the same LWW gate.
	respD := post("/api/workouts", `{"type":"standard","started_at":1000,"ended_at":2000,
	  "duration_seconds":1,"updated_at":300,
	  "entries":[{"move_name":"Squat","move_idx":1,"set_no":1,"reps":9,"weight":100.0,
	              "performed_at":1500,"side":"BOTH","duration_seconds":0}]}`)
	require.Equal(t, http.StatusOK, respD.StatusCode)
	respD.Body.Close()
	ds = pull()
	require.Equal(t, 9, ds.Workouts[0].Entries[0].Reps)

	// A different user sees none of it (per-user isolation end to end).
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/sync", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+otherToken)
	otherResp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer otherResp.Body.Close()
	require.Equal(t, http.StatusOK, otherResp.StatusCode)
	var otherDs model.Dataset
	require.NoError(t, json.NewDecoder(otherResp.Body).Decode(&otherDs))
	require.Empty(t, otherDs.Moves)
	require.Empty(t, otherDs.Workouts)
	require.Empty(t, otherDs.Tombstones)
	require.Nil(t, otherDs.ActiveRegime)
}

func TestContract_ProfileAndBloodPressures(t *testing.T) {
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

	pg := store.New(pool)
	srv := httptest.NewServer(NewRouter(pg, pg, pg, t.TempDir(), "", 16<<20, false))
	defer srv.Close()
	token := createAndLogin(t, pg, srv.URL, "contract3", "pw")

	push := func(doc string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/sync", strings.NewReader(doc))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		resp.Body.Close()
	}
	pull := func() model.Dataset {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/sync", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var ds model.Dataset
		require.NoError(t, json.Unmarshal(body, &ds))
		return ds
	}

	// Round-trip: profile + one reading.
	push(`{"profile":{"height_cm":178,"updated_at":1000},
	       "blood_pressures":[{"date":"2026-07-12","slot":"morning","systolic":128,"diastolic":82,"pulse":65,"updated_at":1000}]}`)
	ds := pull()
	require.NotNil(t, ds.Profile)
	require.NotNil(t, ds.Profile.HeightCm)
	require.Equal(t, 178, *ds.Profile.HeightCm)
	require.Equal(t, int64(1000), ds.Profile.UpdatedAt)
	require.Len(t, ds.BloodPressures, 1)
	require.Equal(t, "morning", ds.BloodPressures[0].Slot)
	require.Equal(t, 128, ds.BloodPressures[0].Systolic)
	require.Equal(t, 82, ds.BloodPressures[0].Diastolic)
	require.NotNil(t, ds.BloodPressures[0].Pulse)
	require.Equal(t, 65, *ds.BloodPressures[0].Pulse)

	// LWW: older profile loses, newer wins; older BP loses, newer (null pulse) wins.
	push(`{"profile":{"height_cm":180,"updated_at":500},
	       "blood_pressures":[{"date":"2026-07-12","slot":"morning","systolic":120,"diastolic":80,"pulse":60,"updated_at":500}]}`)
	ds = pull()
	require.Equal(t, 178, *ds.Profile.HeightCm)
	require.Equal(t, 128, ds.BloodPressures[0].Systolic)

	push(`{"profile":{"height_cm":180,"updated_at":2000},
	       "blood_pressures":[{"date":"2026-07-12","slot":"morning","systolic":130,"diastolic":85,"pulse":null,"updated_at":2000}]}`)
	ds = pull()
	require.Equal(t, 180, *ds.Profile.HeightCm)
	require.Equal(t, 130, ds.BloodPressures[0].Systolic)
	require.Nil(t, ds.BloodPressures[0].Pulse)

	// Null height with a newer stamp clears the value but keeps LWW winning.
	push(`{"profile":{"height_cm":null,"updated_at":3000}}`)
	ds = pull()
	require.NotNil(t, ds.Profile)
	require.Nil(t, ds.Profile.HeightCm)
	require.Equal(t, int64(3000), ds.Profile.UpdatedAt)

	// Evening slot coexists; ordering is morning before evening per date.
	push(`{"blood_pressures":[{"date":"2026-07-12","slot":"evening","systolic":125,"diastolic":81,"pulse":70,"updated_at":2100}]}`)
	ds = pull()
	require.Len(t, ds.BloodPressures, 2)
	require.Equal(t, "morning", ds.BloodPressures[0].Slot)
	require.Equal(t, "evening", ds.BloodPressures[1].Slot)

	// Tombstone deletes the morning reading; a stale re-upload stays dead; a newer one resurrects.
	push(`{"tombstones":[{"entity":"blood_pressure","key":"2026-07-12|morning","deleted_at":3000}]}`)
	ds = pull()
	require.Len(t, ds.BloodPressures, 1)
	require.Equal(t, "evening", ds.BloodPressures[0].Slot)

	push(`{"blood_pressures":[{"date":"2026-07-12","slot":"morning","systolic":131,"diastolic":86,"pulse":null,"updated_at":2500}]}`)
	ds = pull()
	require.Len(t, ds.BloodPressures, 1)

	push(`{"blood_pressures":[{"date":"2026-07-12","slot":"morning","systolic":132,"diastolic":87,"pulse":null,"updated_at":3500}]}`)
	ds = pull()
	require.Len(t, ds.BloodPressures, 2)
	require.Equal(t, 132, ds.BloodPressures[0].Systolic)
}

func TestContract_LoginRateLimitAndTokenExpiry(t *testing.T) {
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
	pg := store.New(pool)

	// trustProxy on so the test can vary the caller IP via X-Forwarded-For.
	srv := httptest.NewServer(NewRouter(pg, pg, pg, t.TempDir(), "", 16<<20, true))
	defer srv.Close()

	hash, err := auth.HashPassword("right-pw")
	require.NoError(t, err)
	_, err = pg.CreateUser(ctx, "victim", hash, "user")
	require.NoError(t, err)
	_, err = pg.CreateUser(ctx, "other", hash, "user")
	require.NoError(t, err)
	_, err = pg.CreateUser(ctx, "fresh", hash, "user")
	require.NoError(t, err)

	login := func(ip, username, password string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/auth/login",
			strings.NewReader(`{"username":"`+username+`","password":"`+password+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", ip)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		resp.Body.Close()
		return resp
	}

	// Same IP hammering: five failures block the IP even for correct creds.
	for i := 0; i < 5; i++ {
		require.Equal(t, http.StatusUnauthorized, login("10.0.0.1", "other", "wrong").StatusCode)
	}
	blocked := login("10.0.0.1", "other", "right-pw")
	require.Equal(t, http.StatusTooManyRequests, blocked.StatusCode)
	require.NotEmpty(t, blocked.Header.Get("Retry-After"))

	// Rotating IPs against one account: the 5th consecutive failure locks the
	// account itself, so even a fresh IP with the right password gets 429.
	ips := []string{"10.0.1.1", "10.0.1.2", "10.0.1.3", "10.0.1.4", "10.0.1.5"}
	for _, ip := range ips {
		require.Equal(t, http.StatusUnauthorized, login(ip, "victim", "wrong").StatusCode)
	}
	require.Equal(t, http.StatusTooManyRequests, login("10.0.1.6", "victim", "right-pw").StatusCode)

	// An untouched account from a clean IP still logs in fine.
	okResp := func() map[string]string {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/auth/login",
			strings.NewReader(`{"username":"fresh","password":"right-pw"}`))
		req.Header.Set("X-Forwarded-For", "10.0.2.9")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var body map[string]string
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
		return body
	}()
	token := okResp["token"]
	require.NotEmpty(t, token)

	// Audit trail exists.
	var attempts int
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT count(*) FROM login_attempts WHERE success = false`).Scan(&attempts))
	require.GreaterOrEqual(t, attempts, 10)

	// Token works, then expires via SQL, then is rejected.
	authedGet := func() int {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/sync", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Forwarded-For", "10.0.2.9")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		resp.Body.Close()
		return resp.StatusCode
	}
	require.Equal(t, http.StatusOK, authedGet())
	_, err = pool.Exec(ctx, `UPDATE auth_tokens SET expires_at = now() - interval '1 day'`)
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, authedGet())
}

func TestContract_BodyGirths(t *testing.T) {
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
	pg := store.New(pool)
	srv := httptest.NewServer(NewRouter(pg, pg, pg, t.TempDir(), "", 16<<20, false))
	defer srv.Close()
	token := createAndLogin(t, pg, srv.URL, "contract4", "pw")

	push := func(doc string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/sync", strings.NewReader(doc))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		resp.Body.Close()
	}
	pull := func() model.Dataset {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/sync", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var ds model.Dataset
		require.NoError(t, json.Unmarshal(body, &ds))
		return ds
	}

	// Round-trip both kinds; chest uploaded first but waist sorts first per date.
	push(`{"body_girths":[
	  {"date":"2026-07-12","kind":"chest","mm":1010,"updated_at":1000},
	  {"date":"2026-07-12","kind":"waist","mm":940,"updated_at":1000}]}`)
	ds := pull()
	require.Len(t, ds.BodyGirths, 2)
	require.Equal(t, "waist", ds.BodyGirths[0].Kind)
	require.Equal(t, 940, ds.BodyGirths[0].Mm)
	require.Equal(t, "chest", ds.BodyGirths[1].Kind)

	// LWW: older loses, newer wins.
	push(`{"body_girths":[{"date":"2026-07-12","kind":"waist","mm":900,"updated_at":500}]}`)
	require.Equal(t, 940, pull().BodyGirths[0].Mm)
	push(`{"body_girths":[{"date":"2026-07-12","kind":"waist","mm":930,"updated_at":2000}]}`)
	require.Equal(t, 930, pull().BodyGirths[0].Mm)

	// Tombstone deletes waist only; stale re-upload stays dead; newer resurrects.
	push(`{"tombstones":[{"entity":"body_girth","key":"2026-07-12|waist","deleted_at":3000}]}`)
	ds = pull()
	require.Len(t, ds.BodyGirths, 1)
	require.Equal(t, "chest", ds.BodyGirths[0].Kind)
	push(`{"body_girths":[{"date":"2026-07-12","kind":"waist","mm":935,"updated_at":2500}]}`)
	require.Len(t, pull().BodyGirths, 1)
	push(`{"body_girths":[{"date":"2026-07-12","kind":"waist","mm":935,"updated_at":3500}]}`)
	require.Len(t, pull().BodyGirths, 2)
}

func TestContract_MoveUUIDs(t *testing.T) {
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
	pg := store.New(pool)
	srv := httptest.NewServer(NewRouter(pg, pg, pg, t.TempDir(), "", 16<<20, false))
	defer srv.Close()
	token := createAndLogin(t, pg, srv.URL, "contract5", "pw")

	push := func(doc string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/sync", strings.NewReader(doc))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		resp.Body.Close()
	}
	pull := func() model.Dataset {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/sync", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var ds model.Dataset
		require.NoError(t, json.Unmarshal(body, &ds))
		return ds
	}

	// v3-style doc without uuid: server derives the deterministic uuid, and the
	// SQL-vs-Go formulas must agree (pinned vector).
	push(`{"moves":[{"name":"Barbell squat","movement_height":"LOWER","movement_group":"LEGS",
	       "weight_note":"","is_enabled":true,"laterality":"BILATERAL","updated_at":1000}]}`)
	ds := pull()
	require.Len(t, ds.Moves, 1)
	require.Equal(t, "9d59e1dc-1e4a-3090-8a56-42ef279b760d", ds.Moves[0].UUID)
	require.Equal(t, model.MoveUUIDFromName("Barbell squat"), ds.Moves[0].UUID)

	// Rename: same uuid, new name, newer stamp — one row, renamed.
	push(`{"moves":[{"uuid":"9d59e1dc-1e4a-3090-8a56-42ef279b760d","name":"Back squat",
	       "movement_height":"LOWER","movement_group":"LEGS","weight_note":"","is_enabled":true,
	       "laterality":"BILATERAL","updated_at":2000}]}`)
	ds = pull()
	require.Len(t, ds.Moves, 1)
	require.Equal(t, "Back squat", ds.Moves[0].Name)
	require.Equal(t, "9d59e1dc-1e4a-3090-8a56-42ef279b760d", ds.Moves[0].UUID)

	// Stale rename loses.
	push(`{"moves":[{"uuid":"9d59e1dc-1e4a-3090-8a56-42ef279b760d","name":"Old name",
	       "movement_height":"LOWER","movement_group":"LEGS","weight_note":"","is_enabled":true,
	       "laterality":"BILATERAL","updated_at":1500}]}`)
	require.Equal(t, "Back squat", pull().Moves[0].Name)

	// New move with a random v4 uuid.
	push(`{"moves":[{"uuid":"e3b0c442-98fc-4d14-9afb-f4c8996fb924","name":"Face pull",
	       "movement_height":"UPPER","movement_group":"PULL","weight_note":"","is_enabled":true,
	       "laterality":"BILATERAL","updated_at":1000}]}`)
	require.Len(t, pull().Moves, 2)

	// Tombstone by uuid deletes the renamed move.
	push(`{"tombstones":[{"entity":"move","key":"9d59e1dc-1e4a-3090-8a56-42ef279b760d","deleted_at":3000}]}`)
	ds = pull()
	require.Len(t, ds.Moves, 1)
	require.Equal(t, "Face pull", ds.Moves[0].Name)

	// Legacy name-keyed tombstone still works.
	push(`{"tombstones":[{"entity":"move","key":"face pull","deleted_at":4000}]}`)
	require.Len(t, pull().Moves, 0)
}

func TestContract_RunRecords(t *testing.T) {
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
	pg := store.New(pool)
	srv := httptest.NewServer(NewRouter(pg, pg, pg, t.TempDir(), "", 16<<20, false))
	defer srv.Close()
	token := createAndLogin(t, pg, srv.URL, "contract6", "pw")

	push := func(doc string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/sync", strings.NewReader(doc))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		resp.Body.Close()
	}
	pull := func() model.Dataset {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/sync", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var ds model.Dataset
		require.NoError(t, json.Unmarshal(body, &ds))
		return ds
	}

	push(`{"run_records":[{"distance_km":5,"seconds":1591,"run_started_at":111,"updated_at":1000},
	       {"distance_km":1,"seconds":290,"run_started_at":111,"updated_at":1000}]}`)
	ds := pull()
	require.Len(t, ds.RunRecords, 2)
	require.Equal(t, 1, ds.RunRecords[0].DistanceKm)
	require.Equal(t, 5, ds.RunRecords[1].DistanceKm)
	require.Equal(t, 1591, ds.RunRecords[1].Seconds)

	// LWW: stale loses, newer wins.
	push(`{"run_records":[{"distance_km":5,"seconds":1500,"run_started_at":222,"updated_at":500}]}`)
	require.Equal(t, 1591, pull().RunRecords[1].Seconds)
	push(`{"run_records":[{"distance_km":5,"seconds":1480,"run_started_at":333,"updated_at":2000}]}`)
	require.Equal(t, 1480, pull().RunRecords[1].Seconds)

	// Tombstone (record recomputed away) deletes; stale re-push stays dead.
	push(`{"tombstones":[{"entity":"run_record","key":"5","deleted_at":3000}]}`)
	require.Len(t, pull().RunRecords, 1)
	push(`{"run_records":[{"distance_km":5,"seconds":1480,"run_started_at":333,"updated_at":2500}]}`)
	require.Len(t, pull().RunRecords, 1)
}
