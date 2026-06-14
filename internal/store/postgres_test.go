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
}
