# Training Calculator — Backup Server

Sync training history between the [Android app](https://github.com/equinoxster/acticity_tracker_android) and the [web dashboard](https://github.com/equinoxster/activity_tracker_web) on a server you control. The Go service stores records in PostgreSQL and keeps progress photos in a separate volume. It can also serve the web dashboard over HTTPS.

## Choose a setup

- **Home server or web development** — follow the [Docker Compose instructions](#deploying-with-docker-compose) for PostgreSQL and an HTTPS API on port 8443.
- **Backend development** — [run the Go service directly](#running-locally-development) against a local test database.
- **Existing installation** — see [backups](#backing-up), [upgrades](#upgrading), and the [operations runbook](RUNBOOK.md).

**Stack:** Go · PostgreSQL · Docker Compose · optional Caddy for HTTPS  
**Auth:** bearer tokens (bcrypt passwords, server-side sha256 token store)  
**Sync:** last-write-wins on client-set `updated_at`; deletions via tombstones  
**Schema:** managed automatically by [goose](https://github.com/pressly/goose) migrations on startup

---

## What it stores

Per user: moves (exercises), workout sessions, HIIT workouts, workout/HIIT/regime templates, body weight log, blood pressure readings, body girth measurements, progression photos, run workouts, and personal records. Conflict resolution is last-write-wins by client clock; deletions win over older edits and lose to newer ones. Admins can inspect user datasets. Progress photos are restricted to their owner. Deleting a user also deletes their records and photos.

---

## Running locally (development)

Use Go 1.26.4 or later and a running PostgreSQL instance. The example assumes a local development database and role named `training`. Set the initial admin credentials in your shell before starting the service.

```bash
export DATABASE_URL=postgres://training:training@localhost:5432/training?sslmode=disable
export ADMIN_USERNAME=admin
read -rsp "Initial admin password: " ADMIN_PASSWORD
export ADMIN_PASSWORD
go run ./cmd/server
```

Without TLS settings, the service listens on HTTP port 8080. Check `curl http://localhost:8080/api/health` for `{"status":"ok"}`. Use a private development environment for this configuration.

```bash
# Run tests (requires Docker — spins up a throwaway Postgres)
go test ./...
```

---

## Deploying with Docker Compose

### 1. Install prerequisites

Docker + the Compose plugin on the host machine.

### 2. Clone the repo

```bash
git clone https://github.com/equinoxster/activity_tracker_backend.git
cd activity_tracker_backend
```

### 3. Create a TLS certificate (LAN / dev)

Replace `192.168.3.5` below with the server’s LAN address. For a local network setup, use [mkcert](https://github.com/FiloSottile/mkcert) to create a certificate trusted by your devices.

```bash
# CachyOS / Arch
sudo pacman -S mkcert
mkcert -install                    # creates and trusts a local CA on this machine
mkdir -p certs
mkcert -cert-file certs/cert.pem -key-file certs/key.pem 192.168.3.5 localhost
```

Trust the CA on every other device: copy `$(mkcert -CAROOT)/rootCA.pem` to the phone and install it (Settings → Security → More security → Install from storage → CA certificate). Import the same file into browsers on other machines.

> For a public domain with a real certificate, see [Serving on the internet](#serving-on-the-internet) below.

### 4. (Optional) Add the webapp

Follow the [web build instructions](https://github.com/equinoxster/activity_tracker_web#check-and-build) to put the compiled site in `webapp-dist/`. The API works without it — skip this if you only need the sync endpoint.

### 5. Create `.env`

Create a `.env` file next to `docker-compose.yml` with the first-boot admin credentials:

```
ADMIN_USERNAME=yourname
ADMIN_PASSWORD=pick-a-strong-password
```

These are only read while no user exists yet. After the first boot you manage accounts through the webapp's admin panel.

### 6. Start

```bash
docker compose up -d --build
```

### 7. Verify

```bash
curl https://localhost:8443/api/health   # → {"status":"ok"}
```

---

## Connecting the app

On each device, open the app and go to **Settings → Account**:

- **Server URL**: `https://<host-ip>:8443`
- Log in with your username and password.

The app syncs automatically on launch and after each workout. Old builds (pre-login) will get 401s until updated.

---

## Managing accounts

- The first boot creates the admin from `.env`.
- Everything else happens in the **webapp's admin panel** (log in as admin → Admin tab): create users, reset passwords, promote, disable, or delete accounts.
- Each token expires after 90 idle days (sliding renewal). Tokens can be revoked individually via logout or by disabling the user.

---

## Upgrading

```bash
git pull
docker compose up -d --build
```

Migrations apply automatically on startup. Back up the database and photos before upgrading.

---

## Backing up

### Database

```bash
docker compose exec db pg_dump -U training training > backup-$(date +%F).sql
```

Restore into a fresh instance:

```bash
docker compose exec -T db psql -U training training < backup-2026-07-12.sql
```

### Photos

Progression photos live on the named volume `photodata`. Confirm the actual volume name with `docker volume ls` before using the example below, especially if you renamed the checkout. Back it up separately alongside the database:

```bash
docker run --rm \
  -v activity_tracker_backend_photodata:/photos \
  -v "$PWD":/backup \
  alpine tar czf /backup/photodata-backup.tar.gz -C /photos .
```

Both `pgdata` and `photodata` must be backed up together — photo metadata lives in Postgres.

---

## Full reset (wipe all data)

```bash
docker compose down -v      # -v deletes the pgdata and photodata volumes
docker compose up -d        # .env credentials seed the fresh instance
```

Then open the app on any device that has your data and tap **Sync now** — the server repopulates from the device.

---

## Serving on the internet

The LAN setup uses mkcert because no public CA will sign a certificate for a private IP. On the internet you get a free, automatically renewed certificate from Let's Encrypt — every device trusts it out of the box.

**What you need:** a domain name (or a free dynamic-DNS name like DuckDNS), an A record pointing at your public IP, and ports 80 + 443 forwarded on your router.

**What changes:** put [Caddy](https://caddyserver.com/) in front. Caddy handles TLS; the Go server runs plain HTTP inside the Docker network.

1. Create a `Caddyfile` next to `docker-compose.yml`:

   ```
   training.example.com {
       reverse_proxy server:8080
   }
   ```

2. Update `docker-compose.yml` — remove TLS from the server, add Caddy:

   ```yaml
   server:
     build: .
     environment:
       DATABASE_URL: postgres://training:training@db:5432/training?sslmode=disable
       PORT: "8080"                      # plain HTTP, internal only
       STATIC_DIR: /webapp
       ADMIN_USERNAME: ${ADMIN_USERNAME:-}
       ADMIN_PASSWORD: ${ADMIN_PASSWORD:-}
     volumes:
       - ./webapp-dist:/webapp:ro
     depends_on:
       db:
         condition: service_healthy
     # no ports: — only Caddy is reachable from outside

   caddy:
     image: caddy:2-alpine
     ports:
       - "80:80"
       - "443:443"
     volumes:
       - ./Caddyfile:/etc/caddy/Caddyfile:ro
       - caddy_data:/data
     depends_on:
       - server
   ```

   Add `caddy_data:` under `volumes:`.

3. Open the firewall: `sudo ufw allow 80,443/tcp` (Let's Encrypt needs port 80 for issuance).

4. In the app and browser use `https://training.example.com` (no port).

**Hardening before exposing it:**

- Long, unique passwords for every account; rotate the bootstrap admin's.
- Postgres stays unpublished (it already is — only `server` reaches it).
- Keep backups on a schedule.
- Update occasionally: `git pull && docker compose up -d --build` plus `docker compose pull` for Postgres/Caddy images.

**Simpler alternative — VPN:** if only your own devices need access, [Tailscale](https://tailscale.com/) is less attack surface than an open port. Install it on the server and phones, keep the LAN compose setup, and use the tailnet address. `tailscale cert` can issue a real certificate for the machine's tailnet name, replacing mkcert entirely.

---

## Troubleshooting

| Symptom | Check |
| --- | --- |
| App says unauthorized / 401 | Not logged in, token revoked, or user is disabled. Log in again in Settings → Account. |
| `curl /api/health` fails | `docker compose ps` — is `server` up? `docker compose logs server`. Missing `ADMIN_USERNAME`/`ADMIN_PASSWORD` in `.env` on first boot exits with a clear error; missing `certs/` files fail TLS startup. |
| Port 8443 already in use | Change the mapping in `docker-compose.yml` (e.g. `"9443:8443"`) and use that port in the URL. |
| Migration error in logs | `docker compose logs server \| grep -i goose`. A fresh `down -v` + `up` recreates the schema from scratch. |
| Devices show different data | Sync is last-write-wins by device clock — verify both devices have sane clocks, then tap Sync now on both, twice (push A → pull B → push B → pull A). |
| Old app version (pre-login) | Gets 401 on every request. Update the app. |
| App: certificate error | The mkcert CA is not installed on that device — install `rootCA.pem` (see step 3 in Deploying). |
| Phone can't reach the server | Host firewall. On UFW: `sudo ufw allow from <lan-subnet> to any port 8443 proto tcp`. Note Docker-published ports often bypass UFW — test `https://<host-ip>:8443/api/health` from the phone first. |

---

## API reference

See the [detailed sync contract](docs/sync-contract.md) for field definitions and compatibility notes.

### Endpoints

| Method | Path | Auth | Description |
| --- | --- | --- | --- |
| `POST` | `/api/auth/login` | — | `{username, password}` → `{token, username, role}` |
| `GET` | `/api/health` | — | `{"status":"ok"}` |
| `POST` | `/api/auth/logout` | bearer | Revoke current token |
| `GET` | `/api/auth/me` | bearer | Current user info |
| `GET` | `/api/sync` | bearer | Pull full sync document |
| `POST` | `/api/sync` | bearer | Push sync document |
| `POST` | `/api/workouts` | bearer | Push a single finished workout |
| `POST` | `/api/photos` | bearer | Upload a JPEG (`taken_at` + `file` multipart, max 10 MB) |
| `GET` | `/api/photos` | bearer | List photos `[{id, taken_at, size_bytes}]` |
| `GET` | `/api/photos/{id}` | bearer | Fetch image bytes |
| `DELETE` | `/api/photos/{id}` | bearer | Delete photo |
| `GET/POST` | `/api/admin/users` | admin | List / create users |
| `PATCH` | `/api/admin/users/{id}` | admin | Update `{password?, role?, disabled?}` |
| `DELETE` | `/api/admin/users/{id}` | admin | Delete user + all their data |
| `GET` | `/api/admin/users/{id}/sync` | admin | Read-only view of a user's dataset |
| `GET` | `/api/admin/login-attempts` | admin | Last 100 attempts + active blocks |

Passwords are bcrypt-hashed. Tokens are opaque random strings (server stores the sha256) and are revocable. `TRUST_PROXY=1` enables real-IP extraction from `X-Forwarded-For` — only set this behind a trusted reverse proxy. TLS is enabled when `TLS_CERT_FILE`/`TLS_KEY_FILE` env vars are set. The webapp SPA is served from `STATIC_DIR` if set. For login rate limiting and account lockout details see `docs/SECURITY.md`.

### Sync document

The `GET/POST /api/sync` body is a JSON object containing arrays for each entity type. All items carry a client-set `updated_at` (epoch milliseconds); an incoming item replaces the stored one only when its `updated_at` is strictly newer. Deletions are expressed as tombstones rather than absent items.

<details>
<summary>Sync contract version history</summary>

**v1** — basic sync of moves, workouts, templates.

**v2** (`0003_sync_v2.sql`) — multi-device LWW. Added `tracking_mode` on moves, `duration_seconds` on entries (JSONB passthrough), `regime_templates` array, `active_regime` object, and `tombstones` array (`{entity, key, deleted_at}`). Tombstone entities: `move`, `workout_template`, `hiit_template`, `workout`, `hiit_workout`, `regime_template`, `active_regime`.

**v3** (`0004_users.sql`) — multi-user with bearer auth. All endpoints moved under `/api`. Added `laterality` on moves (`"BILATERAL"`/`"UNILATERAL"`) and `side` on workout entries (`"BOTH"`/`"LEFT"`/`"RIGHT"`).

**v3.1** (`0005_body_weights.sql`, `0006_run_workouts.sql`) — added `body_weights` (grams, one per calendar date; key = `date` string) and `run_workouts` (GPS runs/walks with splits and points; key = `started_at`; `activity_type`: `running`, `walking`, `treadmill`).

**v3.2** (`0008_user_profiles.sql`, `0009_blood_pressures.sql`) — added `profile` object (`{height_cm, updated_at}`; no tombstone, one row per user) and `blood_pressures` (one per date+slot; key = `"<date>|<slot>"`; slot is `morning` or `evening`).

**v3.3** (`0012_body_girths.sql`) — added `body_girths` (mm, one per date+kind; key = `"<date>|<kind>"`; kind is `waist` or `chest`).

**v4** (`0013_move_uuids.sql`) — moves are identified by UUID (`uuid` field); `name` is now a mutable attribute. Existing moves were backfilled with a deterministic UUID (MD5-v3 over `"tc-move:" + trim+lower(name)`). Clients without `uuid` still import — the server derives it. Move tombstone keys are UUIDs; legacy name keys remain honoured. Workout entries carry `move_uuid` alongside `move_name`.

**v4.1** (`0014_run_records.sql`) — added `run_records` (best times over canonical distances; key = `distance_km`; tombstone entity `run_record`).

**v4.2** — workout entries support `is_skipped` for skipped sets.

**v4.3** (`0015_heart_rate_columns.sql`) — adds optional average and maximum heart rates.

</details>

## License

[MIT](LICENSE)
