// internal/store/postgres_test.go
package store

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"training-calculator-backup/internal/model"
)

var testPool *pgxpool.Pool

func intPtr(v int) *int { return &v }

func TestMain(m *testing.M) {
	ctx := context.Background()

	container, err := tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("training"),
		tcpostgres.WithUsername("test"),
		tcpostgres.WithPassword("test"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(60*time.Second),
		),
	)
	if err != nil {
		log.Fatalf("start postgres container: %v", err)
	}

	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		log.Fatalf("connection string: %v", err)
	}
	if err := Migrate(dsn); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	testPool, err = pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatalf("pool: %v", err)
	}

	code := m.Run()

	testPool.Close()
	_ = container.Terminate(ctx)
	os.Exit(code)
}

// resetDB clears all tables so each test starts clean: data truncated, tokens
// gone, every user except the migration's placeholder admin removed, and the
// placeholder reset to its pristine (empty-hash) state.
func resetDB(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	_, err := testPool.Exec(ctx,
		`TRUNCATE moves, workouts, hiit_workouts, workout_templates, hiit_templates,
		         regime_templates, active_regime, run_workouts, body_weights, tombstones, auth_tokens`)
	require.NoError(t, err)
	_, err = testPool.Exec(ctx, `DELETE FROM users WHERE id <> 1`)
	require.NoError(t, err)
	_, err = testPool.Exec(ctx,
		`UPDATE users SET username = 'admin', password_hash = '', role = 'admin', disabled = false WHERE id = 1`)
	require.NoError(t, err)
}

func TestMigrations_CreateTables(t *testing.T) {
	resetDB(t)
	var n int
	err := testPool.QueryRow(context.Background(),
		`SELECT count(*) FROM information_schema.tables
		 WHERE table_schema='public'
		   AND table_name IN ('moves','workouts','hiit_workouts','workout_templates','hiit_templates')`).Scan(&n)
	require.NoError(t, err)
	require.Equal(t, 5, n)
}

func TestUpsertMoves_InsertsAndUpdates(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	st := New(testPool)

	err := st.UpsertMoves(ctx, 1, []model.Move{
		{Name: "Push Up", MovementHeight: "UPPER", MovementGroup: "PUSH", WeightNote: "BW", IsEnabled: true, UpdatedAt: 1},
		{Name: "", IsEnabled: true}, // blank name -> skipped
	})
	require.NoError(t, err)

	// Re-upsert same name (case-insensitive) with changed fields and a newer
	// timestamp -> one row, updated (LWW requires strictly newer).
	err = st.UpsertMoves(ctx, 1, []model.Move{
		{Name: "push up", MovementHeight: "LOWER", MovementGroup: "LEGS", WeightNote: "x", IsEnabled: false, UpdatedAt: 2},
	})
	require.NoError(t, err)

	ds, err := st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Len(t, ds.Moves, 1)
	require.Equal(t, "LOWER", ds.Moves[0].MovementHeight)
	require.False(t, ds.Moves[0].IsEnabled)
	// Laterality defaults to BILATERAL when omitted.
	require.Equal(t, "BILATERAL", ds.Moves[0].Laterality)

	// Explicit laterality round-trips.
	require.NoError(t, st.UpsertMoves(ctx, 1, []model.Move{
		{Name: "Split Squat", MovementHeight: "LOWER", MovementGroup: "LEGS", IsEnabled: true, Laterality: "UNILATERAL"},
	}))
	ds, err = st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	var split *model.Move
	for i := range ds.Moves {
		if ds.Moves[i].Name == "Split Squat" {
			split = &ds.Moves[i]
		}
	}
	require.NotNil(t, split)
	require.Equal(t, "UNILATERAL", split.Laterality)
}

func TestUpsertWorkout_Idempotent(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	st := New(testPool)

	w := model.Workout{
		StartedAt: 1717000000000, EndedAt: 1717000300000, DurationSeconds: 300,
		AvgHeartRateBpm: intPtr(132), MaxHeartRateBpm: intPtr(154),
		Entries: []model.WorkoutEntry{
			{MoveName: "Push Up", MoveIdx: 1, SetNo: 1, Reps: 12, Weight: 20.5, PerformedAt: 1717000050000, Side: "LEFT"},
			{MoveName: "Push Up", MoveIdx: 1, SetNo: 2, Reps: 0, PerformedAt: 1717000060000, Side: "LEFT", IsSkipped: true},
		},
	}
	require.NoError(t, st.UpsertWorkout(ctx, 1, w))

	w.DurationSeconds = 999 // same started_at -> update, not duplicate
	w.UpdatedAt = 1         // LWW: the edit must be strictly newer to apply
	require.NoError(t, st.UpsertWorkout(ctx, 1, w))

	ds, err := st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Len(t, ds.Workouts, 1)
	require.EqualValues(t, 999, ds.Workouts[0].DurationSeconds)
	require.Equal(t, 132, *ds.Workouts[0].AvgHeartRateBpm)
	require.Equal(t, 154, *ds.Workouts[0].MaxHeartRateBpm)
	require.Len(t, ds.Workouts[0].Entries, 2)
	require.Equal(t, 20.5, ds.Workouts[0].Entries[0].Weight)
	require.Equal(t, "LEFT", ds.Workouts[0].Entries[0].Side)
	require.False(t, ds.Workouts[0].Entries[0].IsSkipped)
	require.True(t, ds.Workouts[0].Entries[1].IsSkipped)
}

func TestUpsertHiitWorkout_Idempotent(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	st := New(testPool)

	move := "Push Up"
	round := 1
	hw := model.HiitWorkout{
		StartedAt: 1717001000000, EndedAt: 1717001300000, DurationSeconds: 300,
		WarmupSeconds: 30, CooldownSeconds: 60, RoundCount: 1,
		TotalActivitySeconds: 30, TotalRestSeconds: 15, AvgHeartRateBpm: intPtr(144), MaxHeartRateBpm: intPtr(168), TemplateName: "Morning HIIT",
		Phases: []model.HiitPhase{
			{PhaseIndex: 1, PhaseType: "WARMUP", DurationSeconds: 30},
			{PhaseIndex: 2, PhaseType: "WORK", RoundIndex: &round, MoveName: &move, DurationSeconds: 30},
		},
	}
	require.NoError(t, st.UpsertHiitWorkout(ctx, 1, hw))
	require.NoError(t, st.UpsertHiitWorkout(ctx, 1, hw))

	ds, err := st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Len(t, ds.HiitWorkouts, 1)
	require.Equal(t, "Morning HIIT", ds.HiitWorkouts[0].TemplateName)
	require.Equal(t, 144, *ds.HiitWorkouts[0].AvgHeartRateBpm)
	require.Equal(t, 168, *ds.HiitWorkouts[0].MaxHeartRateBpm)
	require.Len(t, ds.HiitWorkouts[0].Phases, 2)
	require.Nil(t, ds.HiitWorkouts[0].Phases[0].RoundIndex)
	require.NotNil(t, ds.HiitWorkouts[0].Phases[1].MoveName)
}

func TestUpsertTemplates_Idempotent(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	st := New(testPool)

	require.NoError(t, st.upsertWorkoutTemplates(ctx, testPool, 1, []model.WorkoutTemplate{
		{Name: "A Day", CreatedAt: 1717000000000, Entries: []model.TemplateEntry{{MoveName: "Push Up", MoveIdx: 1, SetNo: 1, Reps: 12, Weight: 0}}},
	}))
	require.NoError(t, st.upsertHiitTemplates(ctx, testPool, 1, []model.HiitTemplate{
		{Name: "Morning HIIT", WarmupSeconds: 30, CooldownSeconds: 60, CreatedAt: 1717000000000,
			Rounds: []model.HiitRound{{RoundIndex: 1, MoveName: "Push Up", ActivitySeconds: 30, RestSeconds: 15}}},
	}))

	ds, err := st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Len(t, ds.WorkoutTemplates, 1)
	require.Len(t, ds.WorkoutTemplates[0].Entries, 1)
	require.Len(t, ds.HiitTemplates, 1)
	require.Len(t, ds.HiitTemplates[0].Rounds, 1)
	require.Equal(t, 30, ds.HiitTemplates[0].WarmupSeconds)
}

func TestUpsertDataset_AllCollections(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	st := New(testPool)

	ds := model.Dataset{
		Moves:            []model.Move{{Name: "Push Up", MovementHeight: "UPPER", MovementGroup: "PUSH", IsEnabled: true}},
		WorkoutTemplates: []model.WorkoutTemplate{{Name: "A Day", CreatedAt: 1, Entries: []model.TemplateEntry{{MoveName: "Push Up", MoveIdx: 1, SetNo: 1, Reps: 10}}}},
		HiitTemplates:    []model.HiitTemplate{{Name: "HIIT", CreatedAt: 1, Rounds: []model.HiitRound{{RoundIndex: 1, MoveName: "Push Up", ActivitySeconds: 30, RestSeconds: 15}}}},
		Workouts:         []model.Workout{{StartedAt: 1000, EndedAt: 2000, DurationSeconds: 1, Entries: []model.WorkoutEntry{{MoveName: "Push Up", MoveIdx: 1, SetNo: 1, Reps: 10, PerformedAt: 1500}}}},
		HiitWorkouts:     []model.HiitWorkout{{StartedAt: 3000, EndedAt: 4000, DurationSeconds: 1, TemplateName: "HIIT", Phases: []model.HiitPhase{{PhaseIndex: 1, PhaseType: "WORK", DurationSeconds: 30}}}},
	}
	require.NoError(t, st.UpsertDataset(ctx, 1, ds))
	// Idempotent: applying twice changes nothing.
	require.NoError(t, st.UpsertDataset(ctx, 1, ds))

	got, err := st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Len(t, got.Moves, 1)
	require.Len(t, got.WorkoutTemplates, 1)
	require.Len(t, got.HiitTemplates, 1)
	require.Len(t, got.Workouts, 1)
	require.Len(t, got.HiitWorkouts, 1)
}

func TestLWW_NewerMoveWins_OlderIgnored(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	s := New(testPool)

	require.NoError(t, s.UpsertMoves(ctx, 1, []model.Move{{Name: "Squat", WeightNote: "v1", UpdatedAt: 100}}))
	// Newer wins.
	require.NoError(t, s.UpsertMoves(ctx, 1, []model.Move{{Name: "Squat", WeightNote: "v2", UpdatedAt: 200}}))
	ds, err := s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Len(t, ds.Moves, 1)
	require.Equal(t, "v2", ds.Moves[0].WeightNote)
	require.Equal(t, int64(200), ds.Moves[0].UpdatedAt)
	// Older ignored.
	require.NoError(t, s.UpsertMoves(ctx, 1, []model.Move{{Name: "Squat", WeightNote: "stale", UpdatedAt: 150}}))
	ds, err = s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "v2", ds.Moves[0].WeightNote)
	// Equal ignored (stored wins ties).
	require.NoError(t, s.UpsertMoves(ctx, 1, []model.Move{{Name: "Squat", WeightNote: "tie", UpdatedAt: 200}}))
	ds, err = s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "v2", ds.Moves[0].WeightNote)
}

func TestLWW_WorkoutEditReplacesEntries(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	s := New(testPool)

	w := model.Workout{StartedAt: 1000, EndedAt: 2000, DurationSeconds: 1,
		Entries:   []model.WorkoutEntry{{MoveName: "Squat", MoveIdx: 1, SetNo: 1, Reps: 5, Weight: 100}},
		UpdatedAt: 100}
	require.NoError(t, s.UpsertWorkout(ctx, 1, w))

	w.Entries[0].Reps = 8
	w.UpdatedAt = 200
	require.NoError(t, s.UpsertWorkout(ctx, 1, w))

	ds, err := s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Len(t, ds.Workouts, 1)
	require.Equal(t, 8, ds.Workouts[0].Entries[0].Reps)
	require.Equal(t, int64(200), ds.Workouts[0].UpdatedAt)
}

func TestMoves_TrackingModeAndDurationSecondsPersist(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	s := New(testPool)

	require.NoError(t, s.UpsertMoves(ctx, 1, []model.Move{{Name: "Plank", TrackingMode: "TIME", UpdatedAt: 1}}))
	require.NoError(t, s.UpsertWorkout(ctx, 1, model.Workout{StartedAt: 1, UpdatedAt: 1,
		Entries: []model.WorkoutEntry{{MoveName: "Plank", MoveIdx: 1, SetNo: 1, DurationSeconds: 60}}}))

	ds, err := s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "TIME", ds.Moves[0].TrackingMode)
	require.Equal(t, 60, ds.Workouts[0].Entries[0].DurationSeconds)
}

func TestV1Payload_InsertsButNeverOverwrites(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	s := New(testPool)

	// v1 client: updated_at absent -> 0. First write inserts.
	require.NoError(t, s.UpsertMoves(ctx, 1, []model.Move{{Name: "Row", WeightNote: "first"}}))
	ds, err := s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "first", ds.Moves[0].WeightNote)
	// Second v1 write (also 0) does not overwrite: LWW requires strictly newer.
	require.NoError(t, s.UpsertMoves(ctx, 1, []model.Move{{Name: "Row", WeightNote: "second"}}))
	ds, err = s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "first", ds.Moves[0].WeightNote)
}

func regimeDoc(t *testing.T, name string, updatedAt int64, extra string) model.RegimeDocument {
	t.Helper()
	raw := `{"name":` + string(mustJSON(t, name)) + `,"updated_at":` +
		strconv.FormatInt(updatedAt, 10) + extra + `}`
	return model.RegimeDocument{Raw: json.RawMessage(raw)}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func TestTombstone_DeletesOlderSparesNewer(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	s := New(testPool)

	require.NoError(t, s.UpsertMoves(ctx, 1, []model.Move{
		{Name: "Old Move", UpdatedAt: 100},
		{Name: "New Move", UpdatedAt: 300},
	}))
	ds := model.NewEmptyDataset()
	ds.Tombstones = []model.Tombstone{
		{Entity: "move", Key: "old move", DeletedAt: 200},
		{Entity: "move", Key: "new move", DeletedAt: 200},
	}
	require.NoError(t, s.UpsertDataset(ctx, 1, ds))

	got, err := s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Len(t, got.Moves, 1)
	require.Equal(t, "New Move", got.Moves[0].Name)
	require.Len(t, got.Tombstones, 2)
}

func TestTombstone_BlocksStaleIncomingButAllowsResurrection(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	s := New(testPool)

	ds := model.NewEmptyDataset()
	ds.Tombstones = []model.Tombstone{{Entity: "workout", Key: "1000", DeletedAt: 500}}
	require.NoError(t, s.UpsertDataset(ctx, 1, ds))

	// Stale incoming (older than tombstone): stays deleted.
	require.NoError(t, s.UpsertWorkout(ctx, 1, model.Workout{StartedAt: 1000, UpdatedAt: 400}))
	got, err := s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Empty(t, got.Workouts)

	// Newer incoming resurrects.
	require.NoError(t, s.UpsertWorkout(ctx, 1, model.Workout{StartedAt: 1000, UpdatedAt: 600}))
	got, err = s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Len(t, got.Workouts, 1)
}

func TestTombstone_MergesByMaxDeletedAt(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	s := New(testPool)

	ds := model.NewEmptyDataset()
	ds.Tombstones = []model.Tombstone{{Entity: "move", Key: "x", DeletedAt: 300}}
	require.NoError(t, s.UpsertDataset(ctx, 1, ds))
	ds.Tombstones = []model.Tombstone{{Entity: "move", Key: "x", DeletedAt: 100}}
	require.NoError(t, s.UpsertDataset(ctx, 1, ds))

	got, err := s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Len(t, got.Tombstones, 1)
	require.Equal(t, int64(300), got.Tombstones[0].DeletedAt)
}

func TestRegime_RoundTripAndLWW(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	s := New(testPool)

	ds := model.NewEmptyDataset()
	ds.RegimeTemplates = []model.RegimeDocument{regimeDoc(t, "Block", 100, `,"total_loops":4`)}
	active := regimeDoc(t, "Block", 100, `,"status":"ACTIVE","current_loop":1`)
	ds.ActiveRegime = &active
	require.NoError(t, s.UpsertDataset(ctx, 1, ds))

	// Newer active regime wins; older regime template ignored.
	ds2 := model.NewEmptyDataset()
	newer := regimeDoc(t, "Block", 200, `,"status":"ACTIVE","current_loop":2`)
	ds2.ActiveRegime = &newer
	ds2.RegimeTemplates = []model.RegimeDocument{regimeDoc(t, "Block", 50, `,"total_loops":9`)}
	require.NoError(t, s.UpsertDataset(ctx, 1, ds2))

	got, err := s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Len(t, got.RegimeTemplates, 1)
	require.Contains(t, string(got.RegimeTemplates[0].Raw), `"total_loops": 4`)
	require.NotNil(t, got.ActiveRegime)
	require.Contains(t, string(got.ActiveRegime.Raw), `"current_loop": 2`)

	// Pushing a dataset with no active regime does NOT delete the stored one.
	require.NoError(t, s.UpsertDataset(ctx, 1, model.NewEmptyDataset()))
	got, err = s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.NotNil(t, got.ActiveRegime)

	// Only a tombstone deletes it.
	ds3 := model.NewEmptyDataset()
	ds3.Tombstones = []model.Tombstone{{Entity: "active_regime", Key: "active", DeletedAt: 300}}
	require.NoError(t, s.UpsertDataset(ctx, 1, ds3))
	got, err = s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Nil(t, got.ActiveRegime)
}

func TestUserIsolation(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	s := New(testPool)

	other, err := s.CreateUser(ctx, "friend", "hash", "user")
	require.NoError(t, err)

	ds1 := model.NewEmptyDataset()
	ds1.Moves = []model.Move{{Name: "Squat", UpdatedAt: 10}}
	ds1.Workouts = []model.Workout{{StartedAt: 1000, UpdatedAt: 10}}
	active1 := regimeDoc(t, "Block A", 10, `,"status":"ACTIVE"`)
	ds1.ActiveRegime = &active1
	require.NoError(t, s.UpsertDataset(ctx, 1, ds1))

	ds2 := model.NewEmptyDataset()
	ds2.Moves = []model.Move{{Name: "Bench", UpdatedAt: 10}}
	ds2.Workouts = []model.Workout{{StartedAt: 1000, UpdatedAt: 10}} // same started_at, different user
	active2 := regimeDoc(t, "Block B", 10, `,"status":"ACTIVE"`)
	ds2.ActiveRegime = &active2
	require.NoError(t, s.UpsertDataset(ctx, other.ID, ds2))

	got1, err := s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Len(t, got1.Moves, 1)
	require.Equal(t, "Squat", got1.Moves[0].Name)
	require.Len(t, got1.Workouts, 1)
	require.Contains(t, string(got1.ActiveRegime.Raw), "Block A")

	got2, err := s.LoadDataset(ctx, other.ID)
	require.NoError(t, err)
	require.Len(t, got2.Moves, 1)
	require.Equal(t, "Bench", got2.Moves[0].Name)
	require.Contains(t, string(got2.ActiveRegime.Raw), "Block B")

	// User 1's tombstone must never delete user 2's rows.
	ds3 := model.NewEmptyDataset()
	ds3.Tombstones = []model.Tombstone{{Entity: "workout", Key: "1000", DeletedAt: 999}}
	require.NoError(t, s.UpsertDataset(ctx, 1, ds3))
	got1, err = s.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Empty(t, got1.Workouts)
	got2, err = s.LoadDataset(ctx, other.ID)
	require.NoError(t, err)
	require.Len(t, got2.Workouts, 1)
}

func TestUpsertBodyWeights_LWWAndTombstones(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	st := New(testPool)

	require.NoError(t, st.UpsertDataset(ctx, 1, model.Dataset{
		BodyWeights: []model.BodyWeight{{Date: "2026-07-10", Grams: 84600, UpdatedAt: 10}},
	}))

	// Older write is ignored (strict LWW).
	require.NoError(t, st.UpsertDataset(ctx, 1, model.Dataset{
		BodyWeights: []model.BodyWeight{{Date: "2026-07-10", Grams: 80000, UpdatedAt: 5}},
	}))
	ds, err := st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Len(t, ds.BodyWeights, 1)
	require.Equal(t, int64(84600), ds.BodyWeights[0].Grams)

	// Strictly newer write wins.
	require.NoError(t, st.UpsertDataset(ctx, 1, model.Dataset{
		BodyWeights: []model.BodyWeight{{Date: "2026-07-10", Grams: 85000, UpdatedAt: 20}},
	}))
	ds, err = st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, int64(85000), ds.BodyWeights[0].Grams)

	// A newer tombstone deletes; an older item cannot resurrect.
	require.NoError(t, st.UpsertDataset(ctx, 1, model.Dataset{
		Tombstones: []model.Tombstone{{Entity: "body_weight", Key: "2026-07-10", DeletedAt: 30}},
	}))
	ds, err = st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Empty(t, ds.BodyWeights)

	require.NoError(t, st.UpsertDataset(ctx, 1, model.Dataset{
		BodyWeights: []model.BodyWeight{{Date: "2026-07-10", Grams: 84000, UpdatedAt: 25}},
	}))
	ds, err = st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Empty(t, ds.BodyWeights)

	// Blank date and non-positive grams are skipped.
	require.NoError(t, st.UpsertDataset(ctx, 1, model.Dataset{
		BodyWeights: []model.BodyWeight{{Date: "  ", Grams: 1000, UpdatedAt: 40}, {Date: "2026-07-11", Grams: 0, UpdatedAt: 40}},
	}))
	ds, err = st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Empty(t, ds.BodyWeights)

	// Per-user isolation.
	u, err := st.CreateUser(ctx, "bw-user2", "hash", "user")
	require.NoError(t, err)
	require.NoError(t, st.UpsertDataset(ctx, u.ID, model.Dataset{
		BodyWeights: []model.BodyWeight{{Date: "2026-07-11", Grams: 70000, UpdatedAt: 1}},
	}))
	ds, err = st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Empty(t, ds.BodyWeights)
	ds, err = st.LoadDataset(ctx, u.ID)
	require.NoError(t, err)
	require.Len(t, ds.BodyWeights, 1)
}

func TestUpsertRunWorkouts_LWWAndTombstones(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	st := New(testPool)

	run := model.RunWorkout{StartedAt: 1720000000000, EndedAt: 1720001800000, ActivityType: "running",
		RouteTag: "lake loop", DistanceM: 5210.4, DurationS: 1712, MaxSpeedMps: 4.9,
		AvgHeartRateBpm: intPtr(147), MaxHeartRateBpm: intPtr(173),
		Splits: json.RawMessage(`[{"km":1,"seconds":331}]`), Points: json.RawMessage(`[[60.1699,24.9384,1720000000000]]`), UpdatedAt: 10}

	require.NoError(t, st.UpsertDataset(ctx, 1, model.Dataset{RunWorkouts: []model.RunWorkout{run}}))

	// Older write is ignored.
	older := run
	older.DistanceM = 1
	older.UpdatedAt = 5
	require.NoError(t, st.UpsertDataset(ctx, 1, model.Dataset{RunWorkouts: []model.RunWorkout{older}}))
	ds, err := st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Len(t, ds.RunWorkouts, 1)
	require.Equal(t, 5210.4, ds.RunWorkouts[0].DistanceM)
	require.Equal(t, "lake loop", ds.RunWorkouts[0].RouteTag)
	require.Equal(t, 147, *ds.RunWorkouts[0].AvgHeartRateBpm)
	require.Equal(t, 173, *ds.RunWorkouts[0].MaxHeartRateBpm)

	// Strictly newer write wins.
	newer := run
	newer.DistanceM = 5300
	newer.UpdatedAt = 20
	require.NoError(t, st.UpsertDataset(ctx, 1, model.Dataset{RunWorkouts: []model.RunWorkout{newer}}))
	ds, err = st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, float64(5300), ds.RunWorkouts[0].DistanceM)

	// Newer tombstone deletes; older item cannot resurrect.
	require.NoError(t, st.UpsertDataset(ctx, 1, model.Dataset{
		Tombstones: []model.Tombstone{{Entity: "run_workout", Key: "1720000000000", DeletedAt: 30}},
	}))
	ds, err = st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Empty(t, ds.RunWorkouts)
	stale := run
	stale.UpdatedAt = 25
	require.NoError(t, st.UpsertDataset(ctx, 1, model.Dataset{RunWorkouts: []model.RunWorkout{stale}}))
	ds, err = st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Empty(t, ds.RunWorkouts)

	// Zero started_at skipped.
	require.NoError(t, st.UpsertDataset(ctx, 1, model.Dataset{
		RunWorkouts: []model.RunWorkout{{StartedAt: 0, ActivityType: "running", UpdatedAt: 40}},
	}))
	ds, err = st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Empty(t, ds.RunWorkouts)

	// Per-user isolation.
	u, err := st.CreateUser(ctx, "run-user2", "hash", "user")
	require.NoError(t, err)
	other := run
	other.StartedAt = 1720009000000
	require.NoError(t, st.UpsertDataset(ctx, u.ID, model.Dataset{RunWorkouts: []model.RunWorkout{other}}))
	ds, err = st.LoadDataset(ctx, 1)
	require.NoError(t, err)
	require.Empty(t, ds.RunWorkouts)
	ds, err = st.LoadDataset(ctx, u.ID)
	require.NoError(t, err)
	require.Len(t, ds.RunWorkouts, 1)
}

func TestMoveVideoPreservedAcrossLegacyUpdates(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	s := New(testPool)
	link := "https://www.youtube.com/watch?v=CayG6UYqL8g"
	empty := ""
	for i, url := range []*string{&link, nil, &empty} {
		move := model.Move{Name: "Bench", YouTubeURL: url, UpdatedAt: int64(i + 1)}
		require.NoError(t, s.UpsertMoves(ctx, 1, []model.Move{move}))
		ds, err := s.LoadDataset(ctx, 1)
		require.NoError(t, err)
		require.Len(t, ds.Moves, 1)
		if url == nil {
			url = &link
		}
		require.Equal(t, url, ds.Moves[0].YouTubeURL)
	}
}
