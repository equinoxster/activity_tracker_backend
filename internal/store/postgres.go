// internal/store/postgres.go
package store

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"training-calculator-backup/internal/model"
)

// normalizeNameKey produces the tombstone key for name-keyed entities.
func normalizeNameKey(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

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
		INSERT INTO moves (name, movement_height, movement_group, weight_note, is_enabled,
		                   laterality, tracking_mode, client_updated_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
		ON CONFLICT (name) DO UPDATE SET
			movement_height   = EXCLUDED.movement_height,
			movement_group    = EXCLUDED.movement_group,
			weight_note       = EXCLUDED.weight_note,
			is_enabled        = EXCLUDED.is_enabled,
			laterality        = EXCLUDED.laterality,
			tracking_mode     = EXCLUDED.tracking_mode,
			client_updated_at = EXCLUDED.client_updated_at,
			updated_at        = now()
		WHERE moves.client_updated_at < EXCLUDED.client_updated_at`
	for _, m := range moves {
		if strings.TrimSpace(m.Name) == "" {
			continue
		}
		laterality := m.Laterality
		if laterality == "" {
			laterality = "BILATERAL"
		}
		trackingMode := m.TrackingMode
		if trackingMode == "" {
			trackingMode = "WEIGHT"
		}
		if skip, err := tombstonedAfter(ctx, q, "move", normalizeNameKey(m.Name), m.UpdatedAt); err != nil {
			return err
		} else if skip {
			continue
		}
		if _, err := q.Exec(ctx, sql, m.Name, m.MovementHeight, m.MovementGroup, m.WeightNote,
			m.IsEnabled, laterality, trackingMode, m.UpdatedAt); err != nil {
			return err
		}
	}
	return nil
}

// tombstonedAfter reports whether a tombstone strictly newer than updatedAt
// exists — such items stay deleted (deletes propagate, newer edits resurrect).
func tombstonedAfter(ctx context.Context, q querier, entity, key string, updatedAt int64) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM tombstones WHERE entity = $1 AND key = $2 AND deleted_at > $3)`,
		entity, key, updatedAt).Scan(&exists)
	return exists, err
}

// LoadDataset returns all stored data. Slices are always non-nil.
func (s *PG) LoadDataset(ctx context.Context) (model.Dataset, error) {
	ds := model.NewEmptyDataset()

	rows, err := s.pool.Query(ctx,
		`SELECT name, movement_height, movement_group, weight_note, is_enabled, laterality,
		        tracking_mode, client_updated_at
		 FROM moves ORDER BY name`)
	if err != nil {
		return ds, err
	}
	defer rows.Close()
	for rows.Next() {
		var m model.Move
		if err := rows.Scan(&m.Name, &m.MovementHeight, &m.MovementGroup, &m.WeightNote, &m.IsEnabled,
			&m.Laterality, &m.TrackingMode, &m.UpdatedAt); err != nil {
			return ds, err
		}
		ds.Moves = append(ds.Moves, m)
	}
	if err := rows.Err(); err != nil {
		return ds, err
	}

	wRows, err := s.pool.Query(ctx,
		`SELECT started_at, ended_at, duration_seconds, entries, client_updated_at FROM workouts ORDER BY started_at`)
	if err != nil {
		return ds, err
	}
	defer wRows.Close()
	for wRows.Next() {
		var w model.Workout
		var entries []byte
		if err := wRows.Scan(&w.StartedAt, &w.EndedAt, &w.DurationSeconds, &entries, &w.UpdatedAt); err != nil {
			return ds, err
		}
		if err := json.Unmarshal(entries, &w.Entries); err != nil {
			return ds, err
		}
		ds.Workouts = append(ds.Workouts, w)
	}
	if err := wRows.Err(); err != nil {
		return ds, err
	}

	hwRows, err := s.pool.Query(ctx,
		`SELECT started_at, ended_at, duration_seconds, warmup_seconds, cooldown_seconds,
		        round_count, total_activity_seconds, total_rest_seconds, template_name, phases,
		        client_updated_at
		 FROM hiit_workouts ORDER BY started_at`)
	if err != nil {
		return ds, err
	}
	defer hwRows.Close()
	for hwRows.Next() {
		var w model.HiitWorkout
		var phases []byte
		if err := hwRows.Scan(&w.StartedAt, &w.EndedAt, &w.DurationSeconds, &w.WarmupSeconds, &w.CooldownSeconds,
			&w.RoundCount, &w.TotalActivitySeconds, &w.TotalRestSeconds, &w.TemplateName, &phases, &w.UpdatedAt); err != nil {
			return ds, err
		}
		if err := json.Unmarshal(phases, &w.Phases); err != nil {
			return ds, err
		}
		ds.HiitWorkouts = append(ds.HiitWorkouts, w)
	}
	if err := hwRows.Err(); err != nil {
		return ds, err
	}

	tRows, err := s.pool.Query(ctx,
		`SELECT name, created_at, entries, client_updated_at FROM workout_templates ORDER BY name`)
	if err != nil {
		return ds, err
	}
	defer tRows.Close()
	for tRows.Next() {
		var t model.WorkoutTemplate
		var entries []byte
		if err := tRows.Scan(&t.Name, &t.CreatedAt, &entries, &t.UpdatedAt); err != nil {
			return ds, err
		}
		if err := json.Unmarshal(entries, &t.Entries); err != nil {
			return ds, err
		}
		ds.WorkoutTemplates = append(ds.WorkoutTemplates, t)
	}
	if err := tRows.Err(); err != nil {
		return ds, err
	}

	htRows, err := s.pool.Query(ctx,
		`SELECT name, warmup_seconds, cooldown_seconds, created_at, rounds, client_updated_at FROM hiit_templates ORDER BY name`)
	if err != nil {
		return ds, err
	}
	defer htRows.Close()
	for htRows.Next() {
		var t model.HiitTemplate
		var rounds []byte
		if err := htRows.Scan(&t.Name, &t.WarmupSeconds, &t.CooldownSeconds, &t.CreatedAt, &rounds, &t.UpdatedAt); err != nil {
			return ds, err
		}
		if err := json.Unmarshal(rounds, &t.Rounds); err != nil {
			return ds, err
		}
		ds.HiitTemplates = append(ds.HiitTemplates, t)
	}
	if err := htRows.Err(); err != nil {
		return ds, err
	}

	rtRows, err := s.pool.Query(ctx, `SELECT payload FROM regime_templates ORDER BY name`)
	if err != nil {
		return ds, err
	}
	defer rtRows.Close()
	for rtRows.Next() {
		var payload []byte
		if err := rtRows.Scan(&payload); err != nil {
			return ds, err
		}
		ds.RegimeTemplates = append(ds.RegimeTemplates, model.RegimeDocument{Raw: payload})
	}
	if err := rtRows.Err(); err != nil {
		return ds, err
	}

	var activePayload []byte
	err = s.pool.QueryRow(ctx, `SELECT payload FROM active_regime WHERE id = 1`).Scan(&activePayload)
	switch {
	case err == nil:
		ds.ActiveRegime = &model.RegimeDocument{Raw: activePayload}
	case errors.Is(err, pgx.ErrNoRows):
		// no active regime
	default:
		return ds, err
	}

	tsRows, err := s.pool.Query(ctx, `SELECT entity, key, deleted_at FROM tombstones ORDER BY entity, key`)
	if err != nil {
		return ds, err
	}
	defer tsRows.Close()
	for tsRows.Next() {
		var t model.Tombstone
		if err := tsRows.Scan(&t.Entity, &t.Key, &t.DeletedAt); err != nil {
			return ds, err
		}
		ds.Tombstones = append(ds.Tombstones, t)
	}
	if err := tsRows.Err(); err != nil {
		return ds, err
	}
	return ds, nil
}

// jsonBytes marshals v to JSON for a jsonb column.
func jsonBytes(v any) ([]byte, error) { return json.Marshal(v) }

func (s *PG) UpsertWorkout(ctx context.Context, w model.Workout) error {
	return s.inTx(ctx, func(q querier) error { return upsertWorkout(ctx, q, w) })
}

func upsertWorkout(ctx context.Context, q querier, w model.Workout) error {
	entries, err := jsonBytes(w.Entries)
	if err != nil {
		return err
	}
	if skip, err := tombstonedAfter(ctx, q, "workout", strconv.FormatInt(w.StartedAt, 10), w.UpdatedAt); err != nil {
		return err
	} else if skip {
		return nil
	}
	const sql = `
		INSERT INTO workouts (started_at, ended_at, duration_seconds, entries, client_updated_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (started_at) DO UPDATE SET
			ended_at          = EXCLUDED.ended_at,
			duration_seconds  = EXCLUDED.duration_seconds,
			entries           = EXCLUDED.entries,
			client_updated_at = EXCLUDED.client_updated_at,
			updated_at        = now()
		WHERE workouts.client_updated_at < EXCLUDED.client_updated_at`
	_, err = q.Exec(ctx, sql, w.StartedAt, w.EndedAt, w.DurationSeconds, entries, w.UpdatedAt)
	return err
}

func (s *PG) UpsertHiitWorkout(ctx context.Context, w model.HiitWorkout) error {
	return s.inTx(ctx, func(q querier) error { return upsertHiitWorkout(ctx, q, w) })
}

func upsertHiitWorkout(ctx context.Context, q querier, w model.HiitWorkout) error {
	phases, err := jsonBytes(w.Phases)
	if err != nil {
		return err
	}
	if skip, err := tombstonedAfter(ctx, q, "hiit_workout", strconv.FormatInt(w.StartedAt, 10), w.UpdatedAt); err != nil {
		return err
	} else if skip {
		return nil
	}
	const sql = `
		INSERT INTO hiit_workouts (
			started_at, ended_at, duration_seconds, warmup_seconds, cooldown_seconds,
			round_count, total_activity_seconds, total_rest_seconds, template_name, phases,
			client_updated_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11, now())
		ON CONFLICT (started_at) DO UPDATE SET
			ended_at               = EXCLUDED.ended_at,
			duration_seconds       = EXCLUDED.duration_seconds,
			warmup_seconds         = EXCLUDED.warmup_seconds,
			cooldown_seconds       = EXCLUDED.cooldown_seconds,
			round_count            = EXCLUDED.round_count,
			total_activity_seconds = EXCLUDED.total_activity_seconds,
			total_rest_seconds     = EXCLUDED.total_rest_seconds,
			template_name          = EXCLUDED.template_name,
			phases                 = EXCLUDED.phases,
			client_updated_at      = EXCLUDED.client_updated_at,
			updated_at             = now()
		WHERE hiit_workouts.client_updated_at < EXCLUDED.client_updated_at`
	_, err = q.Exec(ctx, sql,
		w.StartedAt, w.EndedAt, w.DurationSeconds, w.WarmupSeconds, w.CooldownSeconds,
		w.RoundCount, w.TotalActivitySeconds, w.TotalRestSeconds, w.TemplateName, phases, w.UpdatedAt)
	return err
}

func (s *PG) upsertWorkoutTemplates(ctx context.Context, q querier, ts []model.WorkoutTemplate) error {
	const sql = `
		INSERT INTO workout_templates (name, created_at, entries, client_updated_at, updated_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (name) DO UPDATE SET
			created_at        = EXCLUDED.created_at,
			entries           = EXCLUDED.entries,
			client_updated_at = EXCLUDED.client_updated_at,
			updated_at        = now()
		WHERE workout_templates.client_updated_at < EXCLUDED.client_updated_at`
	for _, t := range ts {
		if strings.TrimSpace(t.Name) == "" {
			continue
		}
		if skip, err := tombstonedAfter(ctx, q, "workout_template", normalizeNameKey(t.Name), t.UpdatedAt); err != nil {
			return err
		} else if skip {
			continue
		}
		entries, err := jsonBytes(t.Entries)
		if err != nil {
			return err
		}
		if _, err := q.Exec(ctx, sql, t.Name, t.CreatedAt, entries, t.UpdatedAt); err != nil {
			return err
		}
	}
	return nil
}

func (s *PG) upsertHiitTemplates(ctx context.Context, q querier, ts []model.HiitTemplate) error {
	const sql = `
		INSERT INTO hiit_templates (name, warmup_seconds, cooldown_seconds, created_at, rounds, client_updated_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, now())
		ON CONFLICT (name) DO UPDATE SET
			warmup_seconds    = EXCLUDED.warmup_seconds,
			cooldown_seconds  = EXCLUDED.cooldown_seconds,
			created_at        = EXCLUDED.created_at,
			rounds            = EXCLUDED.rounds,
			client_updated_at = EXCLUDED.client_updated_at,
			updated_at        = now()
		WHERE hiit_templates.client_updated_at < EXCLUDED.client_updated_at`
	for _, t := range ts {
		if strings.TrimSpace(t.Name) == "" {
			continue
		}
		if skip, err := tombstonedAfter(ctx, q, "hiit_template", normalizeNameKey(t.Name), t.UpdatedAt); err != nil {
			return err
		} else if skip {
			continue
		}
		rounds, err := jsonBytes(t.Rounds)
		if err != nil {
			return err
		}
		if _, err := q.Exec(ctx, sql, t.Name, t.WarmupSeconds, t.CooldownSeconds, t.CreatedAt, rounds, t.UpdatedAt); err != nil {
			return err
		}
	}
	return nil
}

func (s *PG) UpsertDataset(ctx context.Context, ds model.Dataset) error {
	return s.inTx(ctx, func(q querier) error {
		if err := upsertMoves(ctx, q, ds.Moves); err != nil {
			return err
		}
		if err := s.upsertWorkoutTemplates(ctx, q, ds.WorkoutTemplates); err != nil {
			return err
		}
		if err := s.upsertHiitTemplates(ctx, q, ds.HiitTemplates); err != nil {
			return err
		}
		for _, w := range ds.Workouts {
			if err := upsertWorkout(ctx, q, w); err != nil {
				return err
			}
		}
		for _, w := range ds.HiitWorkouts {
			if err := upsertHiitWorkout(ctx, q, w); err != nil {
				return err
			}
		}
		return nil
	})
}
