# Training Calculator Backup — Runbook

The REST sync server for the Training Calculator Android app. Go binary +
PostgreSQL, run with docker compose. Data lives in the named Docker volume
`pgdata` and survives container restarts and image upgrades. The schema is
created and upgraded automatically at startup (goose migrations).

## First deployment

1. Install Docker + the compose plugin on the host.
2. Clone this repo onto the host.
3. Create the HTTPS dev certificate (CachyOS / Arch):
   ```bash
   sudo pacman -S mkcert
   mkcert -install                     # creates + trusts a local CA on this machine
   mkdir -p certs
   mkcert -cert-file certs/cert.pem -key-file certs/key.pem 192.168.3.5 localhost
   ```
   Trust the CA on every other device: copy `$(mkcert -CAROOT)/rootCA.pem`
   to the phone and install it (Settings → Security → More security →
   Install from storage → CA certificate); import the same file into
   browsers on other machines.
4. Put the built webapp in `webapp-dist/` (see the webapp repo), or leave the
   placeholder — the API works without it.
5. Create a `.env` next to `docker-compose.yml` with the first-boot admin:
   ```
   ADMIN_USERNAME=okko
   ADMIN_PASSWORD=<pick-a-password>
   ```
   These are only read while no user exists yet.
6. Start everything:
   ```bash
   docker compose up -d --build
   ```
7. Check it's alive:
   ```bash
   curl -k https://localhost:8443/api/health        # {"status":"ok"}
   ```

## Accounts

- The first boot creates the admin from `.env`. Everything else happens in
  the **webapp's admin panel** (log in as the admin → Admin): create users,
  reset passwords, promote/disable/delete.
- Every request needs `Authorization: Bearer <token>`; tokens come from
  `POST /api/auth/login` and are revoked by logout or by disabling the user.
- Each user sees only their own data; deleting a user deletes their data.

## Connecting the app

On every device, in the app: **Settings → Account**
- **Server URL**: `https://<host-ip>:8443`
- Log in with your username and password.

The app syncs automatically when it launches and pushes each workout when
you finish it. Old app builds (pre-login) get 401s until updated.

## Upgrading the server

```bash
git pull
docker compose up -d --build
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
docker compose up -d        # .env admin credentials seed the fresh instance
```

Then open the app on a device that has your data and tap **Sync now** — the
server repopulates from the device.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| App says unauthorized / 401 | Not logged in, token revoked, or the user was disabled. Log in again in Settings → Account. |
| `curl /api/health` fails | `docker compose ps` — is `server` up? `docker compose logs server`. First boot without `ADMIN_USERNAME`/`ADMIN_PASSWORD` in `.env` exits with a clear error; missing `certs/` files fail TLS startup. |
| Port 8443 already in use | Change the mapping in `docker-compose.yml` (e.g. `"9443:8443"`) and use that port in the URL. |
| Migration error in logs | `docker compose logs server \| grep -i goose`. A fresh `down -v` + `up` recreates the schema from scratch. |
| Devices show different data | Sync is last-write-wins by device clock — check both devices have sane clocks, then Sync now on both, twice (push A → pull B → push B → pull A). |
| Old app version (pre-login) | Gets 401 on every request — the account cutover is breaking. Update the app. |
| App: certificate error | The mkcert CA is not installed on that device — install `rootCA.pem` (see First deployment step 3). |
| Phone can't reach the server at all | Host firewall. On the current host (UFW): `sudo ufw allow from <lan-subnet> to any port 8443 proto tcp`. Note Docker-published ports often bypass UFW anyway — test `https://<host-ip>:8443/api/health` from the phone first. |

## Serving on the internet with a real certificate

The LAN setup uses mkcert because no public authority will sign a certificate
for a private IP. On the internet you get a free, automatically renewed
certificate from Let's Encrypt instead — every device trusts it out of the
box, so the mkcert CA installs are no longer needed.

**What you need:** a domain name (any registrar, or a free dynamic-DNS name
like DuckDNS if your home IP changes), an A record pointing at your public
IP, and ports 80 + 443 forwarded on your router to this machine.

**What changes:** put Caddy in front. Caddy obtains and renews the
certificate automatically; the Go server drops back to plain HTTP inside the
Docker network (TLS terminates at Caddy).

1. `Caddyfile` next to `docker-compose.yml` (replace the domain):

   ```
   training.example.com {
       reverse_proxy server:8080
   }
   ```

2. Compose changes — server loses TLS + published port, Caddy is added:

   ```yaml
   server:
     build: .
     environment:
       DATABASE_URL: postgres://training:training@db:5432/training?sslmode=disable
       PORT: "8080"                       # plain HTTP, internal only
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
       - caddy_data:/data          # keeps the issued certificates
     depends_on:
       - server
   ```

   and add `caddy_data:` under `volumes:`.

3. Firewall: `sudo ufw allow 80,443/tcp` (Let's Encrypt needs 80 for
   issuance; everything else redirects to 443).

4. Client changes: in the app and browser use `https://training.example.com`
   (no port). Remove nothing — the app's network security config already
   trusts public CAs; the mkcert CA on devices simply becomes unused.

**Hardening before exposing it** (the login is your only wall):

- Long, unique passwords for every account; rotate the bootstrap admin's.
- Postgres stays unpublished (it already is — only `server` reaches it).
- Add basic rate limiting in the Caddyfile if you ever see brute-force noise.
- Keep backups (`pg_dump` section above) on a schedule.
- Update occasionally: `git pull && docker compose up -d --build` plus
  `docker compose pull` for Postgres/Caddy images.

**Simpler alternative — VPN instead of exposure:** if only your own devices
need access, Tailscale (or WireGuard) is less attack surface than an open
port: install it on the server and phones, keep the LAN compose setup, and
use the tailnet address. `tailscale cert` can even issue a real certificate
for the machine's tailnet name, replacing mkcert without opening any ports.

## What the server stores

Per user: one row per move / template / regime template (keyed by name,
case-insensitive), per workout (keyed by start timestamp), plus one active
regime document and a tombstone per deletion. Users see only their own data.
Conflict resolution is last-write-wins on the client-set `updated_at`;
deletions win over older edits and lose to newer ones.

## Photo storage

Progression photos are files on the named volume `photodata` (mounted at
`/photos`, env `PHOTOS_DIR`), one subdirectory per user id. Metadata lives in
Postgres, so **both** `pgdata` and `photodata` must be backed up together:

    docker run --rm -v training-calculator-backup_photodata:/photos \
      -v "$PWD":/backup alpine tar czf /backup/photodata-backup.tar.gz -C /photos .

Deleting a user from the admin panel removes their photo directory from the
volume. `docker compose down -v` deletes photos along with the database.
