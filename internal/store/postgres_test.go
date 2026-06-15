// internal/store/postgres_test.go
package store

import (
	"context"
	"log"
	"os"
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

// resetDB clears all tables so each test starts clean.
func resetDB(t *testing.T) {
	t.Helper()
	_, err := testPool.Exec(context.Background(),
		`TRUNCATE moves, workouts, hiit_workouts, workout_templates, hiit_templates`)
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

	err := st.UpsertMoves(ctx, []model.Move{
		{Name: "Push Up", MovementHeight: "UPPER", MovementGroup: "PUSH", WeightNote: "BW", IsEnabled: true},
		{Name: "", IsEnabled: true}, // blank name -> skipped
	})
	require.NoError(t, err)

	// Re-upsert same name (case-insensitive) with changed fields -> one row, updated.
	err = st.UpsertMoves(ctx, []model.Move{
		{Name: "push up", MovementHeight: "LOWER", MovementGroup: "LEGS", WeightNote: "x", IsEnabled: false},
	})
	require.NoError(t, err)

	ds, err := st.LoadDataset(ctx)
	require.NoError(t, err)
	require.Len(t, ds.Moves, 1)
	require.Equal(t, "LOWER", ds.Moves[0].MovementHeight)
	require.False(t, ds.Moves[0].IsEnabled)
	// Laterality defaults to BILATERAL when omitted.
	require.Equal(t, "BILATERAL", ds.Moves[0].Laterality)

	// Explicit laterality round-trips.
	require.NoError(t, st.UpsertMoves(ctx, []model.Move{
		{Name: "Split Squat", MovementHeight: "LOWER", MovementGroup: "LEGS", IsEnabled: true, Laterality: "UNILATERAL"},
	}))
	ds, err = st.LoadDataset(ctx)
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
		Entries: []model.WorkoutEntry{{MoveName: "Push Up", MoveIdx: 1, SetNo: 1, Reps: 12, Weight: 20.5, PerformedAt: 1717000050000, Side: "LEFT"}},
	}
	require.NoError(t, st.UpsertWorkout(ctx, w))

	w.DurationSeconds = 999 // same started_at -> update, not duplicate
	require.NoError(t, st.UpsertWorkout(ctx, w))

	ds, err := st.LoadDataset(ctx)
	require.NoError(t, err)
	require.Len(t, ds.Workouts, 1)
	require.EqualValues(t, 999, ds.Workouts[0].DurationSeconds)
	require.Len(t, ds.Workouts[0].Entries, 1)
	require.Equal(t, 20.5, ds.Workouts[0].Entries[0].Weight)
	require.Equal(t, "LEFT", ds.Workouts[0].Entries[0].Side)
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
		TotalActivitySeconds: 30, TotalRestSeconds: 15, TemplateName: "Morning HIIT",
		Phases: []model.HiitPhase{
			{PhaseIndex: 1, PhaseType: "WARMUP", DurationSeconds: 30},
			{PhaseIndex: 2, PhaseType: "WORK", RoundIndex: &round, MoveName: &move, DurationSeconds: 30},
		},
	}
	require.NoError(t, st.UpsertHiitWorkout(ctx, hw))
	require.NoError(t, st.UpsertHiitWorkout(ctx, hw))

	ds, err := st.LoadDataset(ctx)
	require.NoError(t, err)
	require.Len(t, ds.HiitWorkouts, 1)
	require.Equal(t, "Morning HIIT", ds.HiitWorkouts[0].TemplateName)
	require.Len(t, ds.HiitWorkouts[0].Phases, 2)
	require.Nil(t, ds.HiitWorkouts[0].Phases[0].RoundIndex)
	require.NotNil(t, ds.HiitWorkouts[0].Phases[1].MoveName)
}

func TestUpsertTemplates_Idempotent(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	st := New(testPool)

	require.NoError(t, st.upsertWorkoutTemplates(ctx, testPool, []model.WorkoutTemplate{
		{Name: "A Day", CreatedAt: 1717000000000, Entries: []model.TemplateEntry{{MoveName: "Push Up", MoveIdx: 1, SetNo: 1, Reps: 12, Weight: 0}}},
	}))
	require.NoError(t, st.upsertHiitTemplates(ctx, testPool, []model.HiitTemplate{
		{Name: "Morning HIIT", WarmupSeconds: 30, CooldownSeconds: 60, CreatedAt: 1717000000000,
			Rounds: []model.HiitRound{{RoundIndex: 1, MoveName: "Push Up", ActivitySeconds: 30, RestSeconds: 15}}},
	}))

	ds, err := st.LoadDataset(ctx)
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
	require.NoError(t, st.UpsertDataset(ctx, ds))
	// Idempotent: applying twice changes nothing.
	require.NoError(t, st.UpsertDataset(ctx, ds))

	got, err := st.LoadDataset(ctx)
	require.NoError(t, err)
	require.Len(t, got.Moves, 1)
	require.Len(t, got.WorkoutTemplates, 1)
	require.Len(t, got.HiitTemplates, 1)
	require.Len(t, got.Workouts, 1)
	require.Len(t, got.HiitWorkouts, 1)
}
