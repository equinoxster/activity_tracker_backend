-- internal/store/migrations/0013_move_uuids.sql
-- +goose Up
ALTER TABLE moves ADD COLUMN uuid uuid;
-- Deterministic v3-style uuid from the normalized name: every client derives
-- the identical value independently (matches Kotlin UUID.nameUUIDFromBytes).
UPDATE moves SET uuid = encode(
    set_byte(
        set_byte(
            decode(md5('tc-move:' || lower(btrim(name::text))), 'hex'),
            6, (get_byte(decode(md5('tc-move:' || lower(btrim(name::text))), 'hex'), 6) & 15) | 48
        ),
        8, (get_byte(decode(md5('tc-move:' || lower(btrim(name::text))), 'hex'), 8) & 63) | 128
    ),
    'hex')::uuid;
ALTER TABLE moves ALTER COLUMN uuid SET NOT NULL;
CREATE UNIQUE INDEX moves_user_uuid_idx ON moves (user_id, uuid);
