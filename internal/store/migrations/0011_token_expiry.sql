-- internal/store/migrations/0011_token_expiry.sql
-- +goose Up
ALTER TABLE auth_tokens
    ADD COLUMN expires_at timestamptz NOT NULL DEFAULT now() + interval '90 days';
