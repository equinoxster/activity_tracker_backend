# Training Calculator — Backup Server

Single-user Go + PostgreSQL service implementing the Training Calculator app's REST sync contract.
See `docs/backup-server-design.md` in the app repo for the full design.

## Sync contract notes

Moves carry a `laterality` field (`"BILATERAL"` default, or `"UNILATERAL"`), persisted as
a `moves` column (migration `0002_laterality.sql`). Workout entries carry a `side` field
(`"BOTH"` default, `"LEFT"`, `"RIGHT"`); entries are stored as JSONB, so `side` round-trips
without a schema change. Both fields default when omitted, so older clients interoperate.

### Contract v2 (migration `0003_sync_v2.sql`)

Multi-device last-write-wins sync. Every item carries a client-set `updated_at`
(epoch millis): an incoming item replaces the stored one only when its
`updated_at` is strictly newer. Additions:

- Moves gain `tracking_mode` (`"WEIGHT"` default, or `"TIME"`); workout and
  template entries gain `duration_seconds` (JSONB passthrough).
- `workouts`, `hiit_workouts`, `workout_templates`, `hiit_templates`, `moves`
  all carry `updated_at`; the single-workout `POST /workouts` body accepts it too.
- **`regime_templates`** (array) and **`active_regime`** (object or `null`):
  opaque client documents stored verbatim as JSONB; the server extracts only
  `name`/`updated_at` for keying and LWW. Pushing `"active_regime": null`
  never deletes the stored one.
- **`tombstones`** (array of `{"entity","key","deleted_at"}`): deletions.
  Entities: `move`, `workout_template`, `hiit_template`, `workout`,
  `hiit_workout`, `regime_template`, `active_regime`. Keys are
  lowercased+trimmed names, decimal `started_at`, or `"active"`. A tombstone
  deletes an item only when `deleted_at` is newer than the item's
  `updated_at`; a newer item resurrects. Tombstones merge by max and are
  returned by `GET /sync`.

v1 clients still work: their payloads parse with `updated_at = 0`, so new
items insert but existing ones are never overwritten.

### Contract v3 (migration `0004_users.sql`)

Multi-user with bearer-token auth. The sync document shape is unchanged; the
user is implied by the token, and every endpoint moved under `/api`:

- Open: `POST /api/auth/login` (`{username,password}` → `{token,username,role}`),
  `GET /api/health`
- Authenticated (`Authorization: Bearer <token>`): `POST /api/auth/logout`,
  `GET /api/auth/me`, `GET/POST /api/sync`, `POST /api/workouts`
- Admin only: `GET/POST /api/admin/users`, `PATCH /api/admin/users/{id}`
  (`{password?,role?,disabled?}`), `DELETE /api/admin/users/{id}` (cascades
  the user's data; self-delete and demoting/disabling the last admin → 400),
  `GET /api/admin/users/{id}/sync` (read-only view of that user's dataset)

Passwords are bcrypt-hashed; tokens are opaque (server stores the sha256) and
revocable. `X-Api-Key` and `POST /moves` are retired. The server serves TLS
when `TLS_CERT_FILE`/`TLS_KEY_FILE` are set and hosts the webapp build from
`STATIC_DIR` with SPA fallback. First boot seeds an admin from
`ADMIN_USERNAME`/`ADMIN_PASSWORD`.

### Contract v3.1 (migrations `0005_body_weights.sql`, `0006_run_workouts.sql`)

Adds two arrays to the sync document.

**`run_workouts`** — finished GPS-tracked runs/walks, full route included:

    "run_workouts": [{"started_at": ..., "ended_at": ..., "activity_type": "running",
       "route_tag": "lake loop", "distance_m": 5210.4, "duration_s": 1712,
       "avg_pace_s_per_km": 328.6, "max_speed_mps": 4.9,
       "splits": [{"km": 1, "seconds": 331}], "points": [[lat, lon, t], ...],
       "updated_at": ...}]

- Key: decimal `started_at` (tombstone entity `run_workout`). Only finished
  runs are pushed; `splits`/`points` are stored as opaque jsonb.
- `activity_type` is `running`, `walking`, or `treadmill`. Treadmill sessions
  carry empty `points`/`splits` and may have `distance_m = 0` (no distance
  entered) — clients treat 0 as "no distance".

**`body_weights`** — body-weight log entries,
always stored in grams, one per calendar date:

    "body_weights": [{"date": "2026-07-12", "grams": 84600, "updated_at": 1770000000000}]

- Key: the `date` string (`YYYY-MM-DD`, device-local), used verbatim as the
  tombstone key for entity `body_weight`. Same strict-LWW rules as every
  other entity.
- Additive: v3 clients that never send the array are unaffected — a missing
  array is treated as empty and never deletes anything (only tombstones do).

### Contract v3.2 (migrations `0008_user_profiles.sql`, `0009_blood_pressures.sql`)

Adds one optional object and one array to the sync document.

**`profile`** — single-value user profile (currently just height, integer cm):

    "profile": {"height_cm": 178, "updated_at": 1770000000000}

- No key, no tombstone: one row per user. Strictly newer `updated_at` wins;
  clearing height is `"height_cm": null` with a newer stamp. A document
  without `profile` leaves the stored one untouched.

**`blood_pressures`** — one reading per (date, slot); `slot` is `morning`
or `evening`, `pulse` is optional (null when not entered):

    "blood_pressures": [{"date": "2026-07-12", "slot": "morning",
       "systolic": 128, "diastolic": 82, "pulse": 65, "updated_at": 1770000000000}]

- Key: `"<date>|<slot>"` (e.g. `2026-07-12|morning`), used as the tombstone
  key for entity `blood_pressure`. Same strict-LWW rules as every other
  entity; readings are returned ordered by date, morning before evening.

### Contract v3.3 (migration `0012_body_girths.sql`)

**`body_girths`** — circumference readings in integer millimetres, one per
(date, kind); `kind` is `waist` or `chest`:

    "body_girths": [{"date": "2026-07-12", "kind": "waist", "mm": 940, "updated_at": 1770000000000}]

- Key: `"<date>|<kind>"`, tombstone entity `body_girth`. Same strict-LWW
  rules; returned ordered by date, waist before chest.

### Contract v4 (migration `0013_move_uuids.sql`)

Moves are identified by a **uuid**; `name` is a mutable attribute (renames are
plain move upserts with the same uuid and a newer stamp). Existing moves were
backfilled with a deterministic uuid — MD5-v3 over `"tc-move:" + trim+lower(name)`,
identical in Kotlin (`UUID.nameUUIDFromBytes`), Go (`model.MoveUUIDFromName`) and
the migration SQL — so all devices converge without coordination.

    "moves": [{"uuid": "9d59e1dc-…", "name": "Back squat", ...}]

- Docs without `uuid` (v3 clients) still import: the server derives it.
- Move tombstone keys are uuids; legacy name keys remain honoured.
- Workout/template/HIIT entries additionally carry `"move_uuid"` next to
  `move_name`; payloads are opaque jsonb server-side, importers resolve
  `move_uuid` first and fall back to `move_name` for old rows.

### Contract v4.1 (migration `0014_run_records.sql`)

**`run_records`** — best times over canonical distances, computed by the app
from a run's per-km splits (best k consecutive splits; running only, never
treadmill), one row per distance:

    "run_records": [{"distance_km": 5, "seconds": 1591, "run_started_at": ..., "updated_at": ...}]

- Key: decimal `distance_km` (tombstone entity `run_record`) — a tombstone
  appears when a record's source run was deleted and nothing else qualifies.
  Same strict-LWW rules as every other entity.

### Contract v4.2 (no migration — JSONB passthrough)

Workout entries carry an `is_skipped` field (`false` default), set when the Android app's
copy-mode workout skips a planned set. Skipped entries are kept in history but excluded from
workout/move statistics. Like `side`, entries are stored as JSONB, so this round-trips without
a schema change — older clients interoperate; the field just defaults to `false` when omitted.

### Contract v4.3 (migration `0015_heart_rate_columns.sql`)

Adds optional `avg_heart_rate_bpm` / `max_heart_rate_bpm` (nullable integers) to
**`workouts`**, **`hiit_workouts`**, and **`run_workouts`** — real Postgres columns (not
JSONB, unlike `is_skipped` above), populated when the Android app has a heart-rate monitor
paired during the session:

    "workouts": [{..., "avg_heart_rate_bpm": 132, "max_heart_rate_bpm": 154, ...}]
    "hiit_workouts": [{..., "avg_heart_rate_bpm": 144, "max_heart_rate_bpm": 168, ...}]
    "run_workouts": [{..., "avg_heart_rate_bpm": 147, "max_heart_rate_bpm": 173, ...}]

- No new entity or tombstone: both fields ride on the parent session's existing key and
  `updated_at`, the same LWW write it already goes through.
- Omitted (`null`) when no monitor was paired; older clients that never send them are
  unaffected — same additive shape as `profile` in v3.2.

### Photos API (migration `0007_photos.sql`)

Progression photos live OUTSIDE the sync document: JPEG files on the
`photodata` volume (`PHOTOS_DIR`, layout `<user_id>/<taken_at>_<rand>.jpg`),
metadata in Postgres. Bearer-authenticated, owner-scoped endpoints:

- `POST /api/photos` — multipart form `taken_at` (epoch ms) + `file`
  (JPEG only, sniffed; max 10 MB → 413/415 otherwise) → `{id, taken_at, size_bytes}`
- `GET /api/photos` — `[{id, taken_at, size_bytes}]`, newest first
- `GET /api/photos/{id}` — the image bytes; 404 when missing OR owned by
  another user (admins included — photos are never browsable by others)
- `DELETE /api/photos/{id}` — removes file + row; same 404 rule

Deleting a user cascades their photo rows and removes their photo directory.

### Login protection & auditing

Failed logins are rate limited: ≥ 5 failures within 60 s from one IP block that
IP for 15 min, and from the 5th consecutive failure an account locks with
exponential backoff (1 s doubling, capped at 15 min). Blocked requests get 429
with `Retry-After`. All attempts land in `login_attempts`
(`GET /api/admin/login-attempts` returns the last 100 plus active blocks —
shown on the admin page). Tokens expire after 90 idle days (sliding renewal).
Set `TRUST_PROXY=1` **only** behind a trusted reverse proxy so the real client
IP (first `X-Forwarded-For` hop) is used for blocking. Full review:
`docs/SECURITY.md`.

Operations (deploy, certificates, backup, reset, troubleshooting): see `RUNBOOK.md`.

## Run

    export DATABASE_URL=postgres://test:test@localhost:5432/training?sslmode=disable
    export ADMIN_USERNAME=okko ADMIN_PASSWORD=change-me   # first boot only
    go run ./cmd/server

## Test (requires Docker)

    go test ./...

**Production:** the API key is sent as a plaintext header — terminate TLS at a reverse proxy.
