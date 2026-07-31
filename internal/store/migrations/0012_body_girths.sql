-- internal/store/migrations/0012_body_girths.sql
-- +goose Up
CREATE TABLE body_girths (
    user_id           bigint      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    date              text        NOT NULL,
    kind              text        NOT NULL,
    mm                int         NOT NULL,
    client_updated_at bigint      NOT NULL DEFAULT 0,
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, date, kind)
);
