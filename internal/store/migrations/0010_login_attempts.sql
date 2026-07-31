-- internal/store/migrations/0010_login_attempts.sql
-- +goose Up
CREATE TABLE login_attempts (
    id       bigserial   PRIMARY KEY,
    at       timestamptz NOT NULL DEFAULT now(),
    ip       text        NOT NULL,
    username text        NOT NULL,
    success  boolean     NOT NULL
);
CREATE INDEX login_attempts_at_idx ON login_attempts (at DESC);
