# Security Review — Training Calculator backend & clients

Date: 2026-07-12. Scope: this Go REST service, the Android app, the webapp.

## Current posture (already in place)

- **Passwords**: bcrypt-hashed at rest; identical error for unknown user / disabled user / wrong password (no user enumeration).
- **Tokens**: 256-bit opaque random values; only the SHA-256 hash is stored; revocable server-side (logout, user delete/disable); **expire after 90 idle days with sliding renewal** (this change).
- **Brute force** (this change): per-IP blacklist — ≥ 5 failed logins within 60 s blocks the IP for 15 min (HTTP 429 + `Retry-After`); per-account exponential lockout (1 s doubling to a 15-min cap) that IP rotation cannot dodge; both evaluated before any bcrypt work, so hammering is also cheap for the server. Every attempt is written to the `login_attempts` audit table and visible on the admin page together with the active blocks.
- **Transport**: TLS served directly when `TLS_CERT_FILE`/`TLS_KEY_FILE` are set.
- **Request limits**: JSON bodies capped by `MAX_BODY_BYTES` (default 16 MiB); photo uploads capped at 10 MB and content-sniffed to JPEG.
- **Authorization**: every data query is owner-scoped by `user_id` from the token; `/api/admin/*` additionally requires the admin role; photo files are served only after an owner check (foreign ids 404, including for admins).
- **Server hardening**: distroless non-root container; no shell in the image; `PHOTOS_DIR` owned by the service user; fail-fast config validation.
- **Android app**: credentials and token in EncryptedSharedPreferences (plaintext fallback only when the keystore is unavailable); photo/DB files in app-private storage; logout wipes the local photo cache.
- **Proxy awareness** (this change): `TRUST_PROXY=1` makes rate limiting use the first `X-Forwarded-For` hop; off by default so untrusted clients cannot spoof their IP.

## Recommendations (ranked)

1. **Run TLS everywhere** — either the built-in TLS or a reverse proxy with HSTS (`Strict-Transport-Security: max-age=31536000`). Never expose the plain-HTTP port beyond localhost.
2. **Back up `pgdata` and `photodata` volumes, encrypted, off the host** (e.g. restic/borg to another machine). Data loss is currently a bigger practical risk than intrusion.
3. **Keep secrets out of docker-compose.yml** — move `ADMIN_PASSWORD` & DB credentials to an `.env` file excluded from the repo, or docker secrets.
4. **Certificate pinning in the Android app** (network security config pinning the server cert/CA) — closes man-in-the-middle with a compromised CA, at the cost of a rebuild on cert rotation.
5. **Host-level protection** — fail2ban/CrowdSec watching the reverse-proxy log adds an outer rate-limit layer and covers non-login endpoints.
6. **Admin action audit** — log admin user-management operations (who disabled/deleted whom, when) to a table like `login_attempts`.
7. **Dependency cadence** — `go get -u ./... && go mod tidy` plus `npm audit` on the webapp on a schedule; distroless base updates with each rebuild.
8. **bcrypt cost review** — verify the cost factor (currently library default) still takes ≥ ~100 ms on the deployment hardware; raise if CPU allows.
9. **Consider WebAuthn/2FA** only if the service is ever exposed for other users; for a personal deployment the measures above dominate.

## Explicit non-goals

CAPTCHA (hostile UX, personal service), public registration, per-endpoint API keys (Bearer tokens already scoped), storing plaintext anything.
