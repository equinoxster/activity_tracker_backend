-- internal/store/migrations/0014_run_records.sql
-- +goose Up
CREATE TABLE run_records (
    user_id           bigint      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    distance_km       int         NOT NULL,
    seconds           int         NOT NULL,
    run_started_at    bigint      NOT NULL,
    client_updated_at bigint      NOT NULL DEFAULT 0,
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, distance_km)
);
