-- internal/store/migrations/0006_run_workouts.sql
-- +goose Up
CREATE TABLE run_workouts (
    user_id           bigint      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    started_at        bigint      NOT NULL,
    ended_at          bigint      NOT NULL,
    activity_type     text        NOT NULL,
    route_tag         text        NOT NULL DEFAULT '',
    distance_m        double precision NOT NULL DEFAULT 0,
    duration_s        bigint      NOT NULL DEFAULT 0,
    avg_pace_s_per_km double precision,
    max_speed_mps     double precision NOT NULL DEFAULT 0,
    splits            jsonb       NOT NULL DEFAULT '[]',
    points            jsonb       NOT NULL DEFAULT '[]',
    client_updated_at bigint      NOT NULL DEFAULT 0,
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, started_at)
);
