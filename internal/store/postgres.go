// internal/store/postgres.go
package store

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"training-calculator-backup/internal/model"
)

// PG is the PostgreSQL-backed Store.
type PG struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *PG { return &PG{pool: pool} }

// querier is satisfied by both *pgxpool.Pool and pgx.Tx.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (s *PG) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *PG) inTx(ctx context.Context, fn func(q querier) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PG) UpsertMoves(ctx context.Context, moves []model.Move) error {
	return s.inTx(ctx, func(q querier) error { return upsertMoves(ctx, q, moves) })
}

func upsertMoves(ctx context.Context, q querier, moves []model.Move) error {
	const sql = `
		INSERT INTO moves (name, movement_height, movement_group, weight_note, is_enabled, updated_at)
		VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (name) DO UPDATE SET
			movement_height = EXCLUDED.movement_height,
			movement_group  = EXCLUDED.movement_group,
			weight_note     = EXCLUDED.weight_note,
			is_enabled      = EXCLUDED.is_enabled,
			updated_at      = now()`
	for _, m := range moves {
		if strings.TrimSpace(m.Name) == "" {
			continue
		}
		if _, err := q.Exec(ctx, sql, m.Name, m.MovementHeight, m.MovementGroup, m.WeightNote, m.IsEnabled); err != nil {
			return err
		}
	}
	return nil
}

// LoadDataset returns all stored data. Slices are always non-nil.
func (s *PG) LoadDataset(ctx context.Context) (model.Dataset, error) {
	ds := model.NewEmptyDataset()

	rows, err := s.pool.Query(ctx,
		`SELECT name, movement_height, movement_group, weight_note, is_enabled FROM moves ORDER BY name`)
	if err != nil {
		return ds, err
	}
	defer rows.Close()
	for rows.Next() {
		var m model.Move
		if err := rows.Scan(&m.Name, &m.MovementHeight, &m.MovementGroup, &m.WeightNote, &m.IsEnabled); err != nil {
			return ds, err
		}
		ds.Moves = append(ds.Moves, m)
	}
	if err := rows.Err(); err != nil {
		return ds, err
	}
	return ds, nil
}

// jsonBytes marshals v to JSON for a jsonb column.
func jsonBytes(v any) ([]byte, error) { return json.Marshal(v) }

// Stub upserts so PG satisfies Store; implemented in later tasks.
func (s *PG) UpsertWorkout(ctx context.Context, w model.Workout) error         { return errNotImplemented }
func (s *PG) UpsertHiitWorkout(ctx context.Context, w model.HiitWorkout) error { return errNotImplemented }
func (s *PG) UpsertDataset(ctx context.Context, ds model.Dataset) error        { return errNotImplemented }

var errNotImplemented = errNotImpl("not implemented")

type errNotImpl string

func (e errNotImpl) Error() string { return string(e) }
