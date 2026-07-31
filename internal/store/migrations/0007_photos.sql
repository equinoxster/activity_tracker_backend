-- internal/store/migrations/0007_photos.sql
-- +goose Up
CREATE TABLE photos (
    id         bigserial   PRIMARY KEY,
    user_id    bigint      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    taken_at   bigint      NOT NULL,
    file_path  text        NOT NULL,
    size_bytes bigint      NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX photos_user_taken_idx ON photos (user_id, taken_at DESC);
