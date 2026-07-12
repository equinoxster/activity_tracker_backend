# Training Calculator Backup — Runbook

The REST sync server for the Training Calculator Android app. Go binary +
PostgreSQL, run with docker compose. Data lives in the named Docker volume
`pgdata` and survives container restarts and image upgrades. The schema is
created and upgraded automatically at startup (goose migrations).

## First deployment

1. Install Docker + the compose plugin on the host.
2. Clone this repo onto the host.
3. Pick an API key (any long random string):
   ```bash
   openssl rand -hex 32
   ```
4. Start everything:
   ```bash
   BACKUP_API_KEY=<your-key> docker compose up -d --build
   ```
   Tip: put the key in a `.env` file next to `docker-compose.yml`
   (`BACKUP_API_KEY=...`) so plain `docker compose up -d` works.
5. Check it's alive:
   ```bash
   curl http://localhost:8080/health        # {"status":"ok"}
   ```

## Connecting the app

On every device, in the app: **Settings → REST API**
- **API URL**: `http://<host-ip>:8080` (no trailing path)
- **API key**: the `BACKUP_API_KEY` value

Then tap **Sync now**. The app also syncs automatically when it launches and
pushes each workout when you finish it.

## Upgrading the server

```bash
git pull
BACKUP_API_KEY=<your-key> docker compose up -d --build
```

Migrations apply automatically on startup. Data is untouched.

## Backing up the database

```bash
docker compose exec db pg_dump -U training training > backup-$(date +%F).sql
```

Restore into a fresh instance:

```bash
docker compose exec -T db psql -U training training < backup-2026-07-12.sql
```

## Full reset (wipe all synced data)

```bash
docker compose down -v      # -v deletes the pgdata volume
BACKUP_API_KEY=<your-key> docker compose up -d
```

Then open the app on a device that has your data and tap **Sync now** — the
server repopulates from the device.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| App says unauthorized / 401 | API key in the app ≠ `BACKUP_API_KEY`. Both are case-sensitive. |
| `curl /health` fails | `docker compose ps` — is `server` up? `docker compose logs server` for the reason. An unset `BACKUP_API_KEY` makes the server exit at startup. |
| Port 8080 already in use | Change the mapping in `docker-compose.yml` (e.g. `"9090:8080"`) and use that port in the app URL. |
| Migration error in logs | `docker compose logs server \| grep -i goose`. A fresh `down -v` + `up` recreates the schema from scratch. |
| Devices show different data | Sync is last-write-wins by device clock — check both devices have sane clocks, then Sync now on both, twice (push A → pull B → push B → pull A). |
| Old app version (pre-v2) | Still accepted: its uploads insert new items but never overwrite existing ones, and it ignores the regime/tombstone sections on pull. |
| App: "cleartext HTTP traffic not allowed" | The app build must include `android:usesCleartextTraffic="true"` (in place since sync v2). Alternatively serve HTTPS via a reverse proxy and use an `https://` URL in the app. |
| Phone can't reach the server at all | Host firewall. On the current host (UFW): `sudo ufw allow from <lan-subnet> to any port 8080 proto tcp`. Note Docker-published ports often bypass UFW anyway — test `http://<host-ip>:8080/health` from the phone first. |

## What the server stores

One row per move / template / regime template (keyed by name,
case-insensitive), per workout (keyed by start timestamp), plus the single
active regime document and a tombstone per deletion. Conflict resolution is
last-write-wins on the client-set `updated_at`; deletions win over older
edits and lose to newer ones.
