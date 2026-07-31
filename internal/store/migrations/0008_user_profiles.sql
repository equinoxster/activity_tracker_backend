-- internal/store/migrations/0008_user_profiles.sql
-- +goose Up
CREATE TABLE user_profiles (
    user_id           bigint      PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    height_cm         int,
    client_updated_at bigint      NOT NULL DEFAULT 0,
    updated_at        timestamptz NOT NULL DEFAULT now()
);
