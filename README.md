# Training Calculator — Backup Server

Single-user Go + PostgreSQL service implementing the Training Calculator app's REST sync contract.
See `docs/backup-server-design.md` in the app repo for the full design.

## Run

    export BACKUP_API_KEY=change-me
    export DATABASE_URL=postgres://test:test@localhost:5432/training?sslmode=disable
    go run ./cmd/server

## Test (requires Docker)

    go test ./...

**Production:** the API key is sent as a plaintext header — terminate TLS at a reverse proxy.
