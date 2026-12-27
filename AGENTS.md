# AGENTS.md

This file provides guidance to coding agents when working with code in this repository.

## Commands

```bash
make start        # Hot-reload dev server (air)
make build        # Build binary
make test         # Run tests with .env.test
make generate     # Run sqlc to regenerate database models/queries
make compose-up   # Start PostgreSQL (port 2017) and MinIO (ports 9010-9011)
make migrate      # Run pending database migrations (tern)
make reset        # Drop, recreate, and migrate database
make deploy       # Deploy to Fly.io
```

Single test: `go test ./handlers/chat/... -run TestSomething`

## Architecture

**Kable** is a Go web app (internal package name: `oj`) for social connections, messaging, quizzes, chess, music downloads, postcards, and AI bots. Chi v5 router, PostgreSQL with pgx/v5 and sqlc-generated queries, server-side rendering via Gomponents (Go component library — not traditional HTML templates), HTMX + SSE on the client.

### Request Flow

```
main.go → handlers/router.go → internal/app/app.go (Service.Routes) → handlers/<feature>/ → services/ + api/ (sqlc) / pgx
```

- `main.go` — connects to Postgres, runs embedded migrations, starts River workers, builds the router, serves HTTP
- `handlers/` — HTTP route handlers, organized by feature (chat, connect, connectkids, me, u, postoffice, fun/, bots, admin/, welcome, etc.)
- `internal/app/` — mounts all authenticated feature routes (`Service.Routes()`)
- `services/` — Business logic (email, family relationships, reachability, room, storage)
- `api/` — sqlc-generated type-safe database layer; **do not edit `*.sql.go` files directly**
- `queries/` — SQL query definitions that feed sqlc; edit here, then run `make generate`
- `worker/` — Background jobs via River (delivery/friend notifications, YouTube audio downloads); River UI mounted at `/admin/river/`
- `internal/` — Shared packages: `app` (ROOT_URL helper), `auth`/`become` middleware, AI client (DeepSeek via OpenAI SDK), config, link builders, resources, text helpers

Authenticated routes pass through `auth.Provider` (session cookie → user in context), `become.Provider` (admin impersonation), and `layout.Provider` (page data: user, background gradient, unread count).

### Database

- Migrations live in `migrations/` (tern v2 format, embedded in binary and run at startup; also via `make migrate`)
- `schema.sql` is a `pg_dump` reference snapshot; migrations are the source of truth
- Add queries in `queries/*.sql`, then run `make generate` to update `api/`
- PostgreSQL connection via `pg-service.conf` service definitions
- Raw ad-hoc queries use `pgxscan` (`github.com/georgysavva/scany/v2`) or `pgxpool` directly

### Templating & UI

Uses [Gomponents](https://www.gomponents.com/) — Go functions that return HTML nodes, not `.gohtml` files. Look for `g.El`, `g.Map`, `g.If`, `g.Text`, and `h.Div` (aliased `maragu.dev/gomponents/html`) patterns. Shared layout in `handlers/layout/`, error rendering in `handlers/render/`. Styling is nes.css with Press Start 2P font; HTMX/hyperscript drive interactions, SSE (`handlers/eventsource/`) pushes chat and user updates.

### Environment

- `.env` — local dev vars
- `.env.test` — test vars (loaded automatically by `make test`)
- Required at startup: `DATABASE_URL`, `ROOT_URL` (panics if missing)
- Other vars: `PORT`, Mailgun (`MAILGUN_DOMAIN`, `MAILGUN_API_KEY`, `MAILGUN_SENDER`), `DEV_EMAIL`, `DEEPSEEK_API_KEY`, MinIO/S3 (`SPACES_KEY`, `SPACES_SECRET`, `SPACES_ENDPOINT`), music (`MUSIC_DOWNLOAD_PATH`, `YTDLP_EXECUTABLE`, `YTDLP_COOKIES_FILE`)
- Nix shell (`nix-shell shell.nix`) provides Go, air, golangci-lint, gopls, PostgreSQL, flyctl, deno
