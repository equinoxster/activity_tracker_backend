-- internal/store/migrations/0009_blood_pressures.sql
-- +goose Up
CREATE TABLE blood_pressures (
    user_id           bigint      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    date              text        NOT NULL,
    slot              text        NOT NULL,
    systolic          int         NOT NULL,
    diastolic         int         NOT NULL,
    pulse             int,
    client_updated_at bigint      NOT NULL DEFAULT 0,
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, date, slot)
);
