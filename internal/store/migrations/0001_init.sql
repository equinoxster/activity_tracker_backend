-- internal/store/migrations/0001_init.sql
-- +goose Up
CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE moves (
    name             citext      PRIMARY KEY,
    movement_height  text        NOT NULL DEFAULT 'LOWER',
    movement_group   text        NOT NULL DEFAULT 'LEGS',
    weight_note      text        NOT NULL DEFAULT '',
    is_enabled       boolean     NOT NULL DEFAULT true,
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE workout_templates (
    name        citext      PRIMARY KEY,
    created_at  bigint      NOT NULL,
    entries     jsonb       NOT NULL DEFAULT '[]'::jsonb,
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE hiit_templates (
    name             citext      PRIMARY KEY,
    warmup_seconds   integer     NOT NULL DEFAULT 0,
    cooldown_seconds integer     NOT NULL DEFAULT 0,
    created_at       bigint      NOT NULL,
    rounds           jsonb       NOT NULL DEFAULT '[]'::jsonb,
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE workouts (
    started_at       bigint      PRIMARY KEY,
    ended_at         bigint,
    duration_seconds bigint      NOT NULL DEFAULT 0,
    entries          jsonb       NOT NULL DEFAULT '[]'::jsonb,
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE hiit_workouts (
    started_at             bigint      PRIMARY KEY,
    ended_at               bigint,
    duration_seconds       bigint      NOT NULL DEFAULT 0,
    warmup_seconds         integer     NOT NULL DEFAULT 0,
    cooldown_seconds       integer     NOT NULL DEFAULT 0,
    round_count            integer     NOT NULL DEFAULT 0,
    total_activity_seconds integer     NOT NULL DEFAULT 0,
    total_rest_seconds     integer     NOT NULL DEFAULT 0,
    template_name          text        NOT NULL DEFAULT '',
    phases                 jsonb       NOT NULL DEFAULT '[]'::jsonb,
    updated_at             timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS hiit_workouts;
DROP TABLE IF EXISTS workouts;
DROP TABLE IF EXISTS hiit_templates;
DROP TABLE IF EXISTS workout_templates;
DROP TABLE IF EXISTS moves;
