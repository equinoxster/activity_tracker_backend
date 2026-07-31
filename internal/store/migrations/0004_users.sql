-- internal/store/migrations/0004_users.sql
-- +goose Up
CREATE TABLE users (
    id            bigserial   PRIMARY KEY,
    username      citext      UNIQUE NOT NULL,
    password_hash text        NOT NULL,
    role          text        NOT NULL CHECK (role IN ('admin','user')),
    disabled      boolean     NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL DEFAULT now()
);
-- Placeholder admin so legacy rows can reference user 1; startup bootstrap
-- fills in the real username and password hash.
INSERT INTO users (id, username, password_hash, role) VALUES (1, 'admin', '', 'admin');
SELECT setval('users_id_seq', 1, true);

CREATE TABLE auth_tokens (
    token_hash   text        PRIMARY KEY,
    user_id      bigint      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);

ALTER TABLE moves ADD COLUMN user_id bigint NOT NULL DEFAULT 1 REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE moves ALTER COLUMN user_id DROP DEFAULT;
ALTER TABLE moves DROP CONSTRAINT moves_pkey;
ALTER TABLE moves ADD PRIMARY KEY (user_id, name);

ALTER TABLE workout_templates ADD COLUMN user_id bigint NOT NULL DEFAULT 1 REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE workout_templates ALTER COLUMN user_id DROP DEFAULT;
ALTER TABLE workout_templates DROP CONSTRAINT workout_templates_pkey;
ALTER TABLE workout_templates ADD PRIMARY KEY (user_id, name);

ALTER TABLE hiit_templates ADD COLUMN user_id bigint NOT NULL DEFAULT 1 REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE hiit_templates ALTER COLUMN user_id DROP DEFAULT;
ALTER TABLE hiit_templates DROP CONSTRAINT hiit_templates_pkey;
ALTER TABLE hiit_templates ADD PRIMARY KEY (user_id, name);

ALTER TABLE regime_templates ADD COLUMN user_id bigint NOT NULL DEFAULT 1 REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE regime_templates ALTER COLUMN user_id DROP DEFAULT;
ALTER TABLE regime_templates DROP CONSTRAINT regime_templates_pkey;
ALTER TABLE regime_templates ADD PRIMARY KEY (user_id, name);

ALTER TABLE workouts ADD COLUMN user_id bigint NOT NULL DEFAULT 1 REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE workouts ALTER COLUMN user_id DROP DEFAULT;
ALTER TABLE workouts DROP CONSTRAINT workouts_pkey;
ALTER TABLE workouts ADD PRIMARY KEY (user_id, started_at);

ALTER TABLE hiit_workouts ADD COLUMN user_id bigint NOT NULL DEFAULT 1 REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE hiit_workouts ALTER COLUMN user_id DROP DEFAULT;
ALTER TABLE hiit_workouts DROP CONSTRAINT hiit_workouts_pkey;
ALTER TABLE hiit_workouts ADD PRIMARY KEY (user_id, started_at);

ALTER TABLE tombstones ADD COLUMN user_id bigint NOT NULL DEFAULT 1 REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE tombstones ALTER COLUMN user_id DROP DEFAULT;
ALTER TABLE tombstones DROP CONSTRAINT tombstones_pkey;
ALTER TABLE tombstones ADD PRIMARY KEY (user_id, entity, key);

ALTER TABLE active_regime ADD COLUMN user_id bigint NOT NULL DEFAULT 1 REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE active_regime ALTER COLUMN user_id DROP DEFAULT;
ALTER TABLE active_regime DROP CONSTRAINT active_regime_pkey;
ALTER TABLE active_regime DROP COLUMN id;
ALTER TABLE active_regime ADD PRIMARY KEY (user_id);

-- +goose Down
ALTER TABLE active_regime DROP CONSTRAINT active_regime_pkey;
ALTER TABLE active_regime ADD COLUMN id integer;
UPDATE active_regime SET id = 1;
ALTER TABLE active_regime ADD PRIMARY KEY (id);
ALTER TABLE active_regime DROP COLUMN user_id;
ALTER TABLE tombstones DROP CONSTRAINT tombstones_pkey;
ALTER TABLE tombstones ADD PRIMARY KEY (entity, key);
ALTER TABLE tombstones DROP COLUMN user_id;
ALTER TABLE hiit_workouts DROP CONSTRAINT hiit_workouts_pkey;
ALTER TABLE hiit_workouts ADD PRIMARY KEY (started_at);
ALTER TABLE hiit_workouts DROP COLUMN user_id;
ALTER TABLE workouts DROP CONSTRAINT workouts_pkey;
ALTER TABLE workouts ADD PRIMARY KEY (started_at);
ALTER TABLE workouts DROP COLUMN user_id;
ALTER TABLE regime_templates DROP CONSTRAINT regime_templates_pkey;
ALTER TABLE regime_templates ADD PRIMARY KEY (name);
ALTER TABLE regime_templates DROP COLUMN user_id;
ALTER TABLE hiit_templates DROP CONSTRAINT hiit_templates_pkey;
ALTER TABLE hiit_templates ADD PRIMARY KEY (name);
ALTER TABLE hiit_templates DROP COLUMN user_id;
ALTER TABLE workout_templates DROP CONSTRAINT workout_templates_pkey;
ALTER TABLE workout_templates ADD PRIMARY KEY (name);
ALTER TABLE workout_templates DROP COLUMN user_id;
ALTER TABLE moves DROP CONSTRAINT moves_pkey;
ALTER TABLE moves ADD PRIMARY KEY (name);
ALTER TABLE moves DROP COLUMN user_id;
DROP TABLE auth_tokens;
DROP TABLE users;
