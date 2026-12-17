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

// normalizeNameKey produces the tombstone key for name-keyed entities.
func normalizeNameKey(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// tombstonedAfter reports whether a tombstone strictly newer than updatedAt
// exists — such items stay deleted (deletes propagate, newer edits resurrect).
func tombstonedAfter(ctx context.Context, q querier, userID int64, entity, key string, updatedAt int64) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM tombstones
		  WHERE user_id = $1 AND entity = $2 AND key = $3 AND deleted_at > $4)`,
		userID, entity, key, updatedAt).Scan(&exists)
	return exists, err
}

func (s *PG) UpsertMoves(ctx context.Context, userID int64, moves []model.Move) error {
	return s.inTx(ctx, func(q querier) error { return upsertMoves(ctx, q, userID, moves) })
}

func upsertMoves(ctx context.Context, q querier, userID int64, moves []model.Move) error {
	const sqlInsert = `
		INSERT INTO moves (user_id, uuid, name, movement_height, movement_group, weight_note, is_enabled,
		                   laterality, tracking_mode, client_updated_at, youtube_url, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, now())
		ON CONFLICT (user_id, name) DO UPDATE SET
			uuid              = EXCLUDED.uuid,
			movement_height   = EXCLUDED.movement_height,
			movement_group    = EXCLUDED.movement_group,
			weight_note       = EXCLUDED.weight_note,
			youtube_url       = COALESCE(EXCLUDED.youtube_url, moves.youtube_url),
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
		uuid := strings.ToLower(strings.TrimSpace(m.UUID))
		if uuid == "" {
			// v3 clients send no uuid; the derived value matches their own backfill.
			uuid = model.MoveUUIDFromName(m.Name)
		}
		// A newer tombstone under either key form keeps the move dead.
		if skip, err := tombstonedAfter(ctx, q, userID, "move", uuid, m.UpdatedAt); err != nil {
			return err
		} else if skip {
			continue
		}
		if skip, err := tombstonedAfter(ctx, q, userID, "move", normalizeNameKey(m.Name), m.UpdatedAt); err != nil {
			return err
		} else if skip {
			continue
		}
		// Rename-aware path: a move upsert is keyed by uuid, name is mutable.
		tag, err := q.Exec(ctx, `
			UPDATE moves SET
				name              = $3,
				movement_height   = $4,
				movement_group    = $5,
				weight_note       = $6,
				youtube_url       = COALESCE($11, youtube_url),
				is_enabled        = $7,
				laterality        = $8,
				tracking_mode     = $9,
				client_updated_at = $10,
				updated_at        = now()
			WHERE user_id = $1 AND uuid = $2 AND client_updated_at < $10`,
			userID, uuid, m.Name, m.MovementHeight, m.MovementGroup, m.WeightNote,
			m.IsEnabled, laterality, trackingMode, m.UpdatedAt, m.YouTubeURL)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				// Rename collides with another move's name: the rename loses,
				// the sync must not fail.
				continue
			}
			return err
		}
		if tag.RowsAffected() > 0 {
			continue
		}
		var exists bool
		if err := q.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM moves WHERE user_id = $1 AND uuid = $2)`,
			userID, uuid).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue // LWW: stored copy is newer
		}
		if _, err := q.Exec(ctx, sqlInsert, userID, uuid, m.Name, m.MovementHeight, m.MovementGroup,
			m.WeightNote, m.IsEnabled, laterality, trackingMode, m.UpdatedAt, m.YouTubeURL); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				continue
			}
			return err
		}
	}
	return nil
}

func upsertRunWorkouts(ctx context.Context, q querier, userID int64, runs []model.RunWorkout) error {
	const sql = `
		INSERT INTO run_workouts (user_id, started_at, ended_at, activity_type, route_tag, distance_m,
		                          duration_s, avg_pace_s_per_km, max_speed_mps, avg_heart_rate_bpm, max_heart_rate_bpm, splits, points,
		                          client_updated_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, now())
		ON CONFLICT (user_id, started_at) DO UPDATE SET
			ended_at          = EXCLUDED.ended_at,
			activity_type     = EXCLUDED.activity_type,
			route_tag         = EXCLUDED.route_tag,
			distance_m        = EXCLUDED.distance_m,
			duration_s        = EXCLUDED.duration_s,
			avg_pace_s_per_km = EXCLUDED.avg_pace_s_per_km,
			max_speed_mps     = EXCLUDED.max_speed_mps,
			avg_heart_rate_bpm = EXCLUDED.avg_heart_rate_bpm,
			max_heart_rate_bpm = EXCLUDED.max_heart_rate_bpm,
			splits            = EXCLUDED.splits,
			points            = EXCLUDED.points,
			client_updated_at = EXCLUDED.client_updated_at,
			updated_at        = now()
		WHERE run_workouts.client_updated_at < EXCLUDED.client_updated_at`
	for _, r := range runs {
		if r.StartedAt == 0 {
			continue
		}
		if skip, err := tombstonedAfter(ctx, q, userID, "run_workout", strconv.FormatInt(r.StartedAt, 10), r.UpdatedAt); err != nil {
			return err
		} else if skip {
			continue
		}
		splits := []byte(r.Splits)
		if len(splits) == 0 {
			splits = []byte("[]")
		}
		points := []byte(r.Points)
		if len(points) == 0 {
			points = []byte("[]")
		}
		if _, err := q.Exec(ctx, sql, userID, r.StartedAt, r.EndedAt, r.ActivityType, r.RouteTag, r.DistanceM,
			r.DurationS, r.AvgPaceSPerKm, r.MaxSpeedMps, r.AvgHeartRateBpm, r.MaxHeartRateBpm, splits, points, r.UpdatedAt); err != nil {
			return err
		}
	}
	return nil
}

func upsertBodyWeights(ctx context.Context, q querier, userID int64, weights []model.BodyWeight) error {
	const sql = `
		INSERT INTO body_weights (user_id, date, grams, client_updated_at, updated_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (user_id, date) DO UPDATE SET
			grams             = EXCLUDED.grams,
			client_updated_at = EXCLUDED.client_updated_at,
			updated_at        = now()
		WHERE body_weights.client_updated_at < EXCLUDED.client_updated_at`
	for _, w := range weights {
		if strings.TrimSpace(w.Date) == "" || w.Grams <= 0 {
			continue
		}
		if skip, err := tombstonedAfter(ctx, q, userID, "body_weight", w.Date, w.UpdatedAt); err != nil {
			return err
		} else if skip {
			continue
		}
		if _, err := q.Exec(ctx, sql, userID, w.Date, w.Grams, w.UpdatedAt); err != nil {
			return err
		}
	}
	return nil
}

func upsertProfile(ctx context.Context, q querier, userID int64, p *model.Profile) error {
	if p == nil {
		return nil
	}
	_, err := q.Exec(ctx, `
		INSERT INTO user_profiles (user_id, height_cm, client_updated_at, updated_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (user_id) DO UPDATE SET
			height_cm         = EXCLUDED.height_cm,
			client_updated_at = EXCLUDED.client_updated_at,
			updated_at        = now()
		WHERE user_profiles.client_updated_at < EXCLUDED.client_updated_at`,
		userID, p.HeightCm, p.UpdatedAt)
	return err
}

func upsertBloodPressures(ctx context.Context, q querier, userID int64, readings []model.BloodPressure) error {
	const sql = `
		INSERT INTO blood_pressures (user_id, date, slot, systolic, diastolic, pulse, client_updated_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now())
		ON CONFLICT (user_id, date, slot) DO UPDATE SET
			systolic          = EXCLUDED.systolic,
			diastolic         = EXCLUDED.diastolic,
			pulse             = EXCLUDED.pulse,
			client_updated_at = EXCLUDED.client_updated_at,
			updated_at        = now()
		WHERE blood_pressures.client_updated_at < EXCLUDED.client_updated_at`
	for _, r := range readings {
		if strings.TrimSpace(r.Date) == "" || (r.Slot != "morning" && r.Slot != "evening") ||
			r.Systolic <= 0 || r.Diastolic <= 0 {
			continue
		}
		if skip, err := tombstonedAfter(ctx, q, userID, "blood_pressure", r.Date+"|"+r.Slot, r.UpdatedAt); err != nil {
			return err
		} else if skip {
			continue
		}
		if _, err := q.Exec(ctx, sql, userID, r.Date, r.Slot, r.Systolic, r.Diastolic, r.Pulse, r.UpdatedAt); err != nil {
			return err
		}
	}
	return nil
}

func upsertBodyGirths(ctx context.Context, q querier, userID int64, girths []model.BodyGirth) error {
	const sql = `
		INSERT INTO body_girths (user_id, date, kind, mm, client_updated_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (user_id, date, kind) DO UPDATE SET
			mm                = EXCLUDED.mm,
			client_updated_at = EXCLUDED.client_updated_at,
			updated_at        = now()
		WHERE body_girths.client_updated_at < EXCLUDED.client_updated_at`
	for _, g := range girths {
		if strings.TrimSpace(g.Date) == "" || (g.Kind != "waist" && g.Kind != "chest") ||
			g.Mm < 100 || g.Mm > 3000 {
			continue
		}
		if skip, err := tombstonedAfter(ctx, q, userID, "body_girth", g.Date+"|"+g.Kind, g.UpdatedAt); err != nil {
			return err
		} else if skip {
			continue
		}
		if _, err := q.Exec(ctx, sql, userID, g.Date, g.Kind, g.Mm, g.UpdatedAt); err != nil {
			return err
		}
	}
	return nil
}

func upsertRunRecords(ctx context.Context, q querier, userID int64, records []model.RunRecord) error {
	const sql = `
		INSERT INTO run_records (user_id, distance_km, seconds, run_started_at, client_updated_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (user_id, distance_km) DO UPDATE SET
			seconds           = EXCLUDED.seconds,
			run_started_at    = EXCLUDED.run_started_at,
			client_updated_at = EXCLUDED.client_updated_at,
			updated_at        = now()
		WHERE run_records.client_updated_at < EXCLUDED.client_updated_at`
	for _, r := range records {
		if r.DistanceKm <= 0 || r.Seconds <= 0 {
			continue
		}
		if skip, err := tombstonedAfter(ctx, q, userID, "run_record", strconv.Itoa(r.DistanceKm), r.UpdatedAt); err != nil {
			return err
		} else if skip {
			continue
		}
		if _, err := q.Exec(ctx, sql, userID, r.DistanceKm, r.Seconds, r.RunStartedAt, r.UpdatedAt); err != nil {
			return err
		}
	}
	return nil
}

// LoadDataset returns all data owned by userID. Slices are always non-nil.
func (s *PG) LoadDataset(ctx context.Context, userID int64) (model.Dataset, error) {
	ds := model.NewEmptyDataset()

	rows, err := s.pool.Query(ctx,
		`SELECT uuid::text, name, movement_height, movement_group, weight_note, is_enabled, laterality,
		        tracking_mode, client_updated_at, youtube_url
		 FROM moves WHERE user_id = $1 ORDER BY name`, userID)
	if err != nil {
		return ds, err
	}
	defer rows.Close()
	for rows.Next() {
		var m model.Move
		if err := rows.Scan(&m.UUID, &m.Name, &m.MovementHeight, &m.MovementGroup, &m.WeightNote, &m.IsEnabled,
			&m.Laterality, &m.TrackingMode, &m.UpdatedAt, &m.YouTubeURL); err != nil {
			return ds, err
		}
		ds.Moves = append(ds.Moves, m)
	}
	if err := rows.Err(); err != nil {
		return ds, err
	}

	wRows, err := s.pool.Query(ctx,
		`SELECT started_at, ended_at, duration_seconds, avg_heart_rate_bpm, max_heart_rate_bpm, entries, client_updated_at
		 FROM workouts WHERE user_id = $1 ORDER BY started_at`, userID)
	if err != nil {
		return ds, err
	}
	defer wRows.Close()
	for wRows.Next() {
		var w model.Workout
		var entries []byte
		if err := wRows.Scan(&w.StartedAt, &w.EndedAt, &w.DurationSeconds, &w.AvgHeartRateBpm, &w.MaxHeartRateBpm, &entries, &w.UpdatedAt); err != nil {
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
		        round_count, total_activity_seconds, total_rest_seconds, avg_heart_rate_bpm, max_heart_rate_bpm, template_name, phases,
		        client_updated_at
		 FROM hiit_workouts WHERE user_id = $1 ORDER BY started_at`, userID)
	if err != nil {
		return ds, err
	}
	defer hwRows.Close()
	for hwRows.Next() {
		var w model.HiitWorkout
		var phases []byte
		if err := hwRows.Scan(&w.StartedAt, &w.EndedAt, &w.DurationSeconds, &w.WarmupSeconds, &w.CooldownSeconds,
			&w.RoundCount, &w.TotalActivitySeconds, &w.TotalRestSeconds, &w.AvgHeartRateBpm, &w.MaxHeartRateBpm, &w.TemplateName, &phases, &w.UpdatedAt); err != nil {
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
		`SELECT name, created_at, entries, client_updated_at
		 FROM workout_templates WHERE user_id = $1 ORDER BY name`, userID)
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
		`SELECT name, warmup_seconds, cooldown_seconds, created_at, rounds, client_updated_at
		 FROM hiit_templates WHERE user_id = $1 ORDER BY name`, userID)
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

	runRows, err := s.pool.Query(ctx,
		`SELECT started_at, ended_at, activity_type, route_tag, distance_m, duration_s,
		        avg_pace_s_per_km, max_speed_mps, avg_heart_rate_bpm, max_heart_rate_bpm, splits, points, client_updated_at
		 FROM run_workouts WHERE user_id = $1 ORDER BY started_at`, userID)
	if err != nil {
		return ds, err
	}
	defer runRows.Close()
	for runRows.Next() {
		var r model.RunWorkout
		var splits, points []byte
		if err := runRows.Scan(&r.StartedAt, &r.EndedAt, &r.ActivityType, &r.RouteTag, &r.DistanceM,
			&r.DurationS, &r.AvgPaceSPerKm, &r.MaxSpeedMps, &r.AvgHeartRateBpm, &r.MaxHeartRateBpm, &splits, &points, &r.UpdatedAt); err != nil {
			return ds, err
		}
		r.Splits = json.RawMessage(splits)
		r.Points = json.RawMessage(points)
		ds.RunWorkouts = append(ds.RunWorkouts, r)
	}
	if err := runRows.Err(); err != nil {
		return ds, err
	}

	bwRows, err := s.pool.Query(ctx,
		`SELECT date, grams, client_updated_at FROM body_weights WHERE user_id = $1 ORDER BY date`, userID)
	if err != nil {
		return ds, err
	}
	defer bwRows.Close()
	for bwRows.Next() {
		var bw model.BodyWeight
		if err := bwRows.Scan(&bw.Date, &bw.Grams, &bw.UpdatedAt); err != nil {
			return ds, err
		}
		ds.BodyWeights = append(ds.BodyWeights, bw)
	}
	if err := bwRows.Err(); err != nil {
		return ds, err
	}

	var profile model.Profile
	err = s.pool.QueryRow(ctx,
		`SELECT height_cm, client_updated_at FROM user_profiles WHERE user_id = $1`, userID).
		Scan(&profile.HeightCm, &profile.UpdatedAt)
	switch {
	case err == nil:
		ds.Profile = &profile
	case errors.Is(err, pgx.ErrNoRows):
		// no profile yet
	default:
		return ds, err
	}

	bpRows, err := s.pool.Query(ctx,
		`SELECT date, slot, systolic, diastolic, pulse, client_updated_at
		 FROM blood_pressures WHERE user_id = $1
		 ORDER BY date, CASE slot WHEN 'morning' THEN 0 ELSE 1 END`, userID)
	if err != nil {
		return ds, err
	}
	defer bpRows.Close()
	for bpRows.Next() {
		var bp model.BloodPressure
		if err := bpRows.Scan(&bp.Date, &bp.Slot, &bp.Systolic, &bp.Diastolic, &bp.Pulse, &bp.UpdatedAt); err != nil {
			return ds, err
		}
		ds.BloodPressures = append(ds.BloodPressures, bp)
	}
	if err := bpRows.Err(); err != nil {
		return ds, err
	}

	bgRows, err := s.pool.Query(ctx,
		`SELECT date, kind, mm, client_updated_at FROM body_girths WHERE user_id = $1
		 ORDER BY date, CASE kind WHEN 'waist' THEN 0 ELSE 1 END`, userID)
	if err != nil {
		return ds, err
	}
	defer bgRows.Close()
	for bgRows.Next() {
		var bg model.BodyGirth
		if err := bgRows.Scan(&bg.Date, &bg.Kind, &bg.Mm, &bg.UpdatedAt); err != nil {
			return ds, err
		}
		ds.BodyGirths = append(ds.BodyGirths, bg)
	}
	if err := bgRows.Err(); err != nil {
		return ds, err
	}

	rrRows, err := s.pool.Query(ctx,
		`SELECT distance_km, seconds, run_started_at, client_updated_at
		 FROM run_records WHERE user_id = $1 ORDER BY distance_km`, userID)
	if err != nil {
		return ds, err
	}
	defer rrRows.Close()
	for rrRows.Next() {
		var rr model.RunRecord
		if err := rrRows.Scan(&rr.DistanceKm, &rr.Seconds, &rr.RunStartedAt, &rr.UpdatedAt); err != nil {
			return ds, err
		}
		ds.RunRecords = append(ds.RunRecords, rr)
	}
	if err := rrRows.Err(); err != nil {
		return ds, err
	}

	rtRows, err := s.pool.Query(ctx,
		`SELECT payload FROM regime_templates WHERE user_id = $1 ORDER BY name`, userID)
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
	err = s.pool.QueryRow(ctx, `SELECT payload FROM active_regime WHERE user_id = $1`, userID).Scan(&activePayload)
	switch {
	case err == nil:
		ds.ActiveRegime = &model.RegimeDocument{Raw: activePayload}
	case errors.Is(err, pgx.ErrNoRows):
		// no active regime
	default:
		return ds, err
	}

	tsRows, err := s.pool.Query(ctx,
		`SELECT entity, key, deleted_at FROM tombstones WHERE user_id = $1 ORDER BY entity, key`, userID)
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

func (s *PG) UpsertWorkout(ctx context.Context, userID int64, w model.Workout) error {
	return s.inTx(ctx, func(q querier) error { return upsertWorkout(ctx, q, userID, w) })
}

func upsertWorkout(ctx context.Context, q querier, userID int64, w model.Workout) error {
	entries, err := jsonBytes(w.Entries)
	if err != nil {
		return err
	}
	if skip, err := tombstonedAfter(ctx, q, userID, "workout", strconv.FormatInt(w.StartedAt, 10), w.UpdatedAt); err != nil {
		return err
	} else if skip {
		return nil
	}
	const sql = `
		INSERT INTO workouts (user_id, started_at, ended_at, duration_seconds, avg_heart_rate_bpm, max_heart_rate_bpm, entries, client_updated_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
		ON CONFLICT (user_id, started_at) DO UPDATE SET
			ended_at          = EXCLUDED.ended_at,
			duration_seconds  = EXCLUDED.duration_seconds,
			avg_heart_rate_bpm = EXCLUDED.avg_heart_rate_bpm,
			max_heart_rate_bpm = EXCLUDED.max_heart_rate_bpm,
			entries           = EXCLUDED.entries,
			client_updated_at = EXCLUDED.client_updated_at,
			updated_at        = now()
		WHERE workouts.client_updated_at < EXCLUDED.client_updated_at`
	_, err = q.Exec(ctx, sql, userID, w.StartedAt, w.EndedAt, w.DurationSeconds, w.AvgHeartRateBpm, w.MaxHeartRateBpm, entries, w.UpdatedAt)
	return err
}

func (s *PG) UpsertHiitWorkout(ctx context.Context, userID int64, w model.HiitWorkout) error {
	return s.inTx(ctx, func(q querier) error { return upsertHiitWorkout(ctx, q, userID, w) })
}

func upsertHiitWorkout(ctx context.Context, q querier, userID int64, w model.HiitWorkout) error {
	phases, err := jsonBytes(w.Phases)
	if err != nil {
		return err
	}
	if skip, err := tombstonedAfter(ctx, q, userID, "hiit_workout", strconv.FormatInt(w.StartedAt, 10), w.UpdatedAt); err != nil {
		return err
	} else if skip {
		return nil
	}
	const sql = `
		INSERT INTO hiit_workouts (
			user_id, started_at, ended_at, duration_seconds, warmup_seconds, cooldown_seconds,
			round_count, total_activity_seconds, total_rest_seconds, avg_heart_rate_bpm, max_heart_rate_bpm, template_name, phases,
			client_updated_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14, now())
		ON CONFLICT (user_id, started_at) DO UPDATE SET
			ended_at               = EXCLUDED.ended_at,
			duration_seconds       = EXCLUDED.duration_seconds,
			warmup_seconds         = EXCLUDED.warmup_seconds,
			cooldown_seconds       = EXCLUDED.cooldown_seconds,
			round_count            = EXCLUDED.round_count,
			total_activity_seconds = EXCLUDED.total_activity_seconds,
			total_rest_seconds     = EXCLUDED.total_rest_seconds,
			avg_heart_rate_bpm     = EXCLUDED.avg_heart_rate_bpm,
			max_heart_rate_bpm     = EXCLUDED.max_heart_rate_bpm,
			template_name          = EXCLUDED.template_name,
			phases                 = EXCLUDED.phases,
			client_updated_at      = EXCLUDED.client_updated_at,
			updated_at             = now()
		WHERE hiit_workouts.client_updated_at < EXCLUDED.client_updated_at`
	_, err = q.Exec(ctx, sql,
		userID, w.StartedAt, w.EndedAt, w.DurationSeconds, w.WarmupSeconds, w.CooldownSeconds,
		w.RoundCount, w.TotalActivitySeconds, w.TotalRestSeconds, w.AvgHeartRateBpm, w.MaxHeartRateBpm, w.TemplateName, phases, w.UpdatedAt)
	return err
}

func (s *PG) upsertWorkoutTemplates(ctx context.Context, q querier, userID int64, ts []model.WorkoutTemplate) error {
	const sql = `
		INSERT INTO workout_templates (user_id, name, created_at, entries, client_updated_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (user_id, name) DO UPDATE SET
			created_at        = EXCLUDED.created_at,
			entries           = EXCLUDED.entries,
			client_updated_at = EXCLUDED.client_updated_at,
			updated_at        = now()
		WHERE workout_templates.client_updated_at < EXCLUDED.client_updated_at`
	for _, t := range ts {
		if strings.TrimSpace(t.Name) == "" {
			continue
		}
		if skip, err := tombstonedAfter(ctx, q, userID, "workout_template", normalizeNameKey(t.Name), t.UpdatedAt); err != nil {
			return err
		} else if skip {
			continue
		}
		entries, err := jsonBytes(t.Entries)
		if err != nil {
			return err
		}
		if _, err := q.Exec(ctx, sql, userID, t.Name, t.CreatedAt, entries, t.UpdatedAt); err != nil {
			return err
		}
	}
	return nil
}

func (s *PG) upsertHiitTemplates(ctx context.Context, q querier, userID int64, ts []model.HiitTemplate) error {
	const sql = `
		INSERT INTO hiit_templates (user_id, name, warmup_seconds, cooldown_seconds, created_at, rounds, client_updated_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now())
		ON CONFLICT (user_id, name) DO UPDATE SET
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
		if skip, err := tombstonedAfter(ctx, q, userID, "hiit_template", normalizeNameKey(t.Name), t.UpdatedAt); err != nil {
			return err
		} else if skip {
			continue
		}
		rounds, err := jsonBytes(t.Rounds)
		if err != nil {
			return err
		}
		if _, err := q.Exec(ctx, sql, userID, t.Name, t.WarmupSeconds, t.CooldownSeconds, t.CreatedAt, rounds, t.UpdatedAt); err != nil {
			return err
		}
	}
	return nil
}

func (s *PG) UpsertDataset(ctx context.Context, userID int64, ds model.Dataset) error {
	return s.inTx(ctx, func(q querier) error {
		// Spec order: merge tombstones, apply deletions, then upsert items
		// (each upsert skips items older than a stored tombstone).
		if err := upsertTombstones(ctx, q, userID, ds.Tombstones); err != nil {
			return err
		}
		for _, t := range ds.Tombstones {
			if err := applyTombstone(ctx, q, userID, t); err != nil {
				return err
			}
		}
		if err := upsertMoves(ctx, q, userID, ds.Moves); err != nil {
			return err
		}
		if err := s.upsertWorkoutTemplates(ctx, q, userID, ds.WorkoutTemplates); err != nil {
			return err
		}
		if err := s.upsertHiitTemplates(ctx, q, userID, ds.HiitTemplates); err != nil {
			return err
		}
		for _, w := range ds.Workouts {
			if err := upsertWorkout(ctx, q, userID, w); err != nil {
				return err
			}
		}
		for _, w := range ds.HiitWorkouts {
			if err := upsertHiitWorkout(ctx, q, userID, w); err != nil {
				return err
			}
		}
		if err := upsertRunWorkouts(ctx, q, userID, ds.RunWorkouts); err != nil {
			return err
		}
		if err := upsertBodyWeights(ctx, q, userID, ds.BodyWeights); err != nil {
			return err
		}
		if err := upsertProfile(ctx, q, userID, ds.Profile); err != nil {
			return err
		}
		if err := upsertBloodPressures(ctx, q, userID, ds.BloodPressures); err != nil {
			return err
		}
		if err := upsertBodyGirths(ctx, q, userID, ds.BodyGirths); err != nil {
			return err
		}
		if err := upsertRunRecords(ctx, q, userID, ds.RunRecords); err != nil {
			return err
		}
		if err := upsertRegimeTemplates(ctx, q, userID, ds.RegimeTemplates); err != nil {
			return err
		}
		return upsertActiveRegime(ctx, q, userID, ds.ActiveRegime)
	})
}

func upsertTombstones(ctx context.Context, q querier, userID int64, ts []model.Tombstone) error {
	const sql = `
		INSERT INTO tombstones (user_id, entity, key, deleted_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, entity, key) DO UPDATE SET
			deleted_at = GREATEST(tombstones.deleted_at, EXCLUDED.deleted_at)`
	for _, t := range ts {
		if t.Entity == "" || t.Key == "" {
			continue
		}
		if _, err := q.Exec(ctx, sql, userID, t.Entity, t.Key, t.DeletedAt); err != nil {
			return err
		}
	}
	return nil
}

// applyTombstone deletes the target row when the tombstone is strictly newer.
func applyTombstone(ctx context.Context, q querier, userID int64, t model.Tombstone) error {
	var sql string
	args := []any{userID, t.Key, t.DeletedAt}
	switch t.Entity {
	case "move":
		// v4 keys are uuids; tombstones recorded before the migration carry names.
		if looksLikeUUID(t.Key) {
			sql = `DELETE FROM moves WHERE user_id = $1 AND uuid = $2::uuid AND client_updated_at < $3`
		} else {
			sql = `DELETE FROM moves WHERE user_id = $1 AND name = $2 AND client_updated_at < $3`
		}
	case "workout_template":
		sql = `DELETE FROM workout_templates WHERE user_id = $1 AND name = $2 AND client_updated_at < $3`
	case "hiit_template":
		sql = `DELETE FROM hiit_templates WHERE user_id = $1 AND name = $2 AND client_updated_at < $3`
	case "regime_template":
		sql = `DELETE FROM regime_templates WHERE user_id = $1 AND name = $2 AND client_updated_at < $3`
	case "body_weight":
		sql = `DELETE FROM body_weights WHERE user_id = $1 AND date = $2 AND client_updated_at < $3`
	case "blood_pressure":
		parts := strings.SplitN(t.Key, "|", 2)
		if len(parts) != 2 {
			return nil
		}
		sql, args = `DELETE FROM blood_pressures WHERE user_id = $1 AND date = $2 AND slot = $3 AND client_updated_at < $4`,
			[]any{userID, parts[0], parts[1], t.DeletedAt}
	case "run_record":
		sql = `DELETE FROM run_records WHERE user_id = $1 AND distance_km = $2::int AND client_updated_at < $3`
	case "body_girth":
		parts := strings.SplitN(t.Key, "|", 2)
		if len(parts) != 2 {
			return nil
		}
		sql, args = `DELETE FROM body_girths WHERE user_id = $1 AND date = $2 AND kind = $3 AND client_updated_at < $4`,
			[]any{userID, parts[0], parts[1], t.DeletedAt}
	case "run_workout":
		started, err := strconv.ParseInt(t.Key, 10, 64)
		if err != nil {
			return nil
		}
		sql, args = `DELETE FROM run_workouts WHERE user_id = $1 AND started_at = $2 AND client_updated_at < $3`,
			[]any{userID, started, t.DeletedAt}
	case "workout":
		started, err := strconv.ParseInt(t.Key, 10, 64)
		if err != nil {
			return nil // malformed key: ignore, never fail the sync
		}
		sql, args = `DELETE FROM workouts WHERE user_id = $1 AND started_at = $2 AND client_updated_at < $3`,
			[]any{userID, started, t.DeletedAt}
	case "hiit_workout":
		started, err := strconv.ParseInt(t.Key, 10, 64)
		if err != nil {
			return nil
		}
		sql, args = `DELETE FROM hiit_workouts WHERE user_id = $1 AND started_at = $2 AND client_updated_at < $3`,
			[]any{userID, started, t.DeletedAt}
	case "active_regime":
		sql, args = `DELETE FROM active_regime WHERE user_id = $1 AND client_updated_at < $2`,
			[]any{userID, t.DeletedAt}
	default:
		return nil // unknown entity from a future client: ignore
	}
	_, err := q.Exec(ctx, sql, args...)
	return err
}

func upsertRegimeTemplates(ctx context.Context, q querier, userID int64, docs []model.RegimeDocument) error {
	const sql = `
		INSERT INTO regime_templates (user_id, name, payload, client_updated_at, updated_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (user_id, name) DO UPDATE SET
			payload           = EXCLUDED.payload,
			client_updated_at = EXCLUDED.client_updated_at,
			updated_at        = now()
		WHERE regime_templates.client_updated_at < EXCLUDED.client_updated_at`
	for _, d := range docs {
		name, updatedAt := d.Meta()
		if strings.TrimSpace(name) == "" {
			continue
		}
		if skip, err := tombstonedAfter(ctx, q, userID, "regime_template", normalizeNameKey(name), updatedAt); err != nil {
			return err
		} else if skip {
			continue
		}
		if _, err := q.Exec(ctx, sql, userID, name, []byte(d.Raw), updatedAt); err != nil {
			return err
		}
	}
	return nil
}

func upsertActiveRegime(ctx context.Context, q querier, userID int64, doc *model.RegimeDocument) error {
	if doc == nil || len(doc.Raw) == 0 || string(doc.Raw) == "null" {
		return nil // absence never deletes; only tombstones do
	}
	_, updatedAt := doc.Meta()
	if skip, err := tombstonedAfter(ctx, q, userID, "active_regime", "active", updatedAt); err != nil {
		return err
	} else if skip {
		return nil
	}
	const sql = `
		INSERT INTO active_regime (user_id, payload, client_updated_at, updated_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (user_id) DO UPDATE SET
			payload           = EXCLUDED.payload,
			client_updated_at = EXCLUDED.client_updated_at,
			updated_at        = now()
		WHERE active_regime.client_updated_at < EXCLUDED.client_updated_at`
	_, err := q.Exec(ctx, sql, userID, []byte(doc.Raw), updatedAt)
	return err
}

// looksLikeUUID distinguishes v4 move-tombstone keys (uuids) from legacy name keys.
func looksLikeUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return false
			}
		}
	}
	return true
}
