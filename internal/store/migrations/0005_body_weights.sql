-- internal/store/migrations/0005_body_weights.sql
-- +goose Up
CREATE TABLE body_weights (
    user_id           bigint      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    date              text        NOT NULL,
    grams             bigint      NOT NULL,
    client_updated_at bigint      NOT NULL DEFAULT 0,
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, date)
);
