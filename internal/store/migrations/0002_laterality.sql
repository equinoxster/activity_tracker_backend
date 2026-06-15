-- internal/store/migrations/0002_laterality.sql
-- +goose Up
ALTER TABLE moves ADD COLUMN laterality text NOT NULL DEFAULT 'BILATERAL';

-- +goose Down
ALTER TABLE moves DROP COLUMN laterality;
