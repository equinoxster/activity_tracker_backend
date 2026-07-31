-- internal/store/migrations/0003_sync_v2.sql
-- +goose Up
ALTER TABLE moves ADD COLUMN tracking_mode text NOT NULL DEFAULT 'WEIGHT';
ALTER TABLE moves ADD COLUMN client_updated_at bigint NOT NULL DEFAULT 0;
ALTER TABLE workout_templates ADD COLUMN client_updated_at bigint NOT NULL DEFAULT 0;
ALTER TABLE hiit_templates ADD COLUMN client_updated_at bigint NOT NULL DEFAULT 0;
ALTER TABLE workouts ADD COLUMN client_updated_at bigint NOT NULL DEFAULT 0;
ALTER TABLE hiit_workouts ADD COLUMN client_updated_at bigint NOT NULL DEFAULT 0;

CREATE TABLE regime_templates (
    name              citext      PRIMARY KEY,
    payload           jsonb       NOT NULL,
    client_updated_at bigint      NOT NULL DEFAULT 0,
    updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE active_regime (
    id                integer     PRIMARY KEY CHECK (id = 1),
    payload           jsonb       NOT NULL,
    client_updated_at bigint      NOT NULL DEFAULT 0,
    updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE tombstones (
    entity     text   NOT NULL,
    key        text   NOT NULL,
    deleted_at bigint NOT NULL,
    PRIMARY KEY (entity, key)
);

-- +goose Down
DROP TABLE IF EXISTS tombstones;
DROP TABLE IF EXISTS active_regime;
DROP TABLE IF EXISTS regime_templates;
ALTER TABLE hiit_workouts DROP COLUMN client_updated_at;
ALTER TABLE workouts DROP COLUMN client_updated_at;
ALTER TABLE hiit_templates DROP COLUMN client_updated_at;
ALTER TABLE workout_templates DROP COLUMN client_updated_at;
ALTER TABLE moves DROP COLUMN client_updated_at;
ALTER TABLE moves DROP COLUMN tracking_mode;
