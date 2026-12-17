-- +goose Up
ALTER TABLE moves ADD COLUMN youtube_url text;

-- +goose Down
ALTER TABLE moves DROP COLUMN youtube_url;
