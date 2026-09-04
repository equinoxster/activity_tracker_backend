-- internal/store/migrations/0015_heart_rate_columns.sql
-- +goose Up
ALTER TABLE workouts ADD COLUMN avg_heart_rate_bpm integer;
ALTER TABLE workouts ADD COLUMN max_heart_rate_bpm integer;

ALTER TABLE hiit_workouts ADD COLUMN avg_heart_rate_bpm integer;
ALTER TABLE hiit_workouts ADD COLUMN max_heart_rate_bpm integer;

ALTER TABLE run_workouts ADD COLUMN avg_heart_rate_bpm integer;
ALTER TABLE run_workouts ADD COLUMN max_heart_rate_bpm integer;

-- +goose Down
ALTER TABLE run_workouts DROP COLUMN IF EXISTS max_heart_rate_bpm;
ALTER TABLE run_workouts DROP COLUMN IF EXISTS avg_heart_rate_bpm;

ALTER TABLE hiit_workouts DROP COLUMN IF EXISTS max_heart_rate_bpm;
ALTER TABLE hiit_workouts DROP COLUMN IF EXISTS avg_heart_rate_bpm;

ALTER TABLE workouts DROP COLUMN IF EXISTS max_heart_rate_bpm;
ALTER TABLE workouts DROP COLUMN IF EXISTS avg_heart_rate_bpm;
