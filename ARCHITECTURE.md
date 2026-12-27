# Kable — Architecture & Patterns

Kable (internal Go module name `oj`) is a server-rendered Go web app for social
connections, messaging, quizzes, chess, music downloads, postcards, and more.
It is a single binary: HTTP server + background job workers + in-binary schema
migrations.

Stack: Go 1.25, Chi v5, PostgreSQL 17 via `pgx/v5`, sqlc for typed queries,
Gomponents for HTML rendering, HTMX + hyperscript + SSE on the client,
River for background jobs, Mailgun for email, MinIO/S3 for object storage,
DeepSeek (OpenAI-compatible) for bot chat, `yt-dlp` for audio extraction.

---

## 1. Directory layout

```
.
├── main.go                  # bootstrap: DB pool, migrations, workers, SSE keepalive, email, HTTP server
├── migrate.go               # embedded tern migrations run at startup
├── schema.sql               # pg_dump of current schema (reference only)
├── sqlc.yaml                # sqlc config + custom Go type overrides
├── Makefile                 # dev/build/test/generate/migrate/deploy targets
├── Dockerfile               # multi-stage build (alpine runtime + python3/deno/ffmpeg for yt-dlp)
├── docker-compose.yml       # local Postgres (2017) + MinIO (9010/9011)
├── fly.toml                 # Fly.io deploy config (app "octopusjr", root https://kable.ca)
├── .air.toml                # hot reload config (builds ./tmp/kable)
│
├── app/app.go               # ROOT_URL parsing + AbsoluteURL helper (duplicate of internal/app)
├── internal/
│   ├── app/app.go           # ROOT_URL parsing + AbsoluteURL (used by router/main)
│   ├── ai/ai.go             # DeepSeek/OpenAI client factory
│   ├── config/config.go     # MustGetenv helper
│   ├── link/link.go         # URL builders for resources (user, chess, friend)
│   ├── middleware/
│   │   ├── auth/            # session-cookie auth -> user in context, redirect to /welcome
│   │   ├── become/          # admin "become user" impersonation via BecomeUserID
│   │   ├── quizctx/         # quiz-specific context middleware
│   │   ├── oj/redirect.go   # legacy/legacy redirect helper
│   │   └── redirect/redirect.go
│   ├── resources/
│   │   ├── parent/          # parent/managed-kids CRUD routes
│   │   └── stickers/        # sticker search/save (DuckDuckGo images)
│   └── text/shorten.go      # text truncation helper
│
├── handlers/                # HTTP layer, one package per feature
│   ├── router.go            # top-level router + middleware wiring
│   ├── layout/              # layout context middleware + page shell (Gomponents)
│   ├── render/              # Error/NotFound rendering helper
│   ├── header/              # HTMX-reloaded header fragment
│   ├── eventsource/         # global go-sse server instance
│   ├── welcome/             # unauthenticated parent/kid sign-in flows
│   ├── me/ & me/editme/     # profile page + profile/avatar editing
│   ├── u/                   # user profile, chess challenge; u/quizzes/* (create/show/view/attempt)
│   ├── chat/                # DM chat page + posting messages + SSE
│   ├── connect/             # parent friend connections
│   ├── connectkids/         # kid friend connections (reachable-kids logic)
│   ├── deliveries/          # email delivery link target / switch-user logout
│   ├── postoffice/          # postcard inbox + compose
│   ├── bots/                # AI bot CRUD + chat threads (OpenAI client)
│   ├── fun/                 # fun hub + gradients, music, notebook, chess, scrapbook, draw
│   ├── admin/               # admin dashboard + quizzes/messages + River UI
│   │   └── middleware/      # admin auth & background-gradient override
│   └── components/          # shared Gomponent helpers
│
├── services/                # business logic shared across handlers/workers
│   ├── email/               # Mailgun wrapper (mocked when MAILGUN_API_KEY=LOCALHOST)
│   ├── storage/             # MinIO/S3 helpers (upload/download/make bucket)
│   ├── room/                # DM room lookup/create (deterministic dm-min-max key)
│   ├── family/              # CreateKid, FindOrCreateParentByEmail
│   └── reachable/           # ReachableKids: friends-of-parents graph query
│
├── api/                     # sqlc-generated Go code (DO NOT EDIT)
├── queries/                 # hand-written SQL query definitions (source for sqlc)
├── migrations/              # tern v2 migrations 001..011 (embedded in binary)
│
├── worker/                  # River background job setup + enqueue helpers
│   ├── worker.go            # global RiverClient, Start(), Notify* enqueue helpers
│   ├── helloworld/          # smoke-test worker
│   ├── notifydelivery/      # email notification for message deliveries
│   ├── notifyfriend/        # parent-friend notification
│   ├── notifykidfriend/     # kid-friend notification
│   └── youtubedownload/     # yt-dlp audio download for /fun/music
│
├── avatar/avatar.go         # Avatar type -> DiceBear URL
├── gradient/gradient.go     # Gradient type: DB-serialized CSS gradients
├── md/md.go                 # Markdown/linkify sanitizer (bluemonday + goldmark + xurls)
├── templatehelpers/         # formatting helpers (Ago, FromNow, html, markdown...)
└── assets/                  # static files served at /assets (SVGs, audio, chess pieces)
```

Note: `app/app.go` and `internal/app/app.go` are identical copies; `main.go`,
`handlers/router.go`, `internal/app` and `handlers/*` import `oj/internal/app`,
while `worker/notifydelivery` and `md` import `oj/app`. Both parse `ROOT_URL` in
`init()` and panic if unset.

---

## 2. Startup flow (`main.go`)

1. `pgxpool.New(ctx, DATABASE_URL)` — shared Postgres pool.
2. `migrateSchema` — acquires a connection, runs embedded `migrations/*.sql`
   with `tern` against `public.schema_version`.
3. `worker.Start(...)` — registers River workers, starts the River client with a
   single default queue (`MaxWorkers: 1`), stores it in global `worker.RiverClient`.
4. Enqueues a `helloworld` job (smoke test).
5. Starts a goroutine sending a `KEEP_ALIVE` SSE message every 30s.
6. Sends a startup email to `DEV_EMAIL`.
7. Builds `handlers.Router(pool, worker.RiverClient)`; optionally starts River UI
   (`admin.RiverUIHandler`, mounted at `/admin/river/`).
8. Listens on `PORT` (default `8080`).

---

## 3. Routing & request flow

```
main.go -> handlers.Router -> chi router
  /                       -> authenticated group
     middleware: auth.Provider -> become.Provider -> layout.Provider
     /                    -> internal/app.Service{Routes()} (all feature routes)
     /admin               -> admin.Service{Routes()} (EnsureAdmin + background)
  /welcome               -> unauthenticated welcome.Service
  /.well-known/*         -> 204
  /assets/*              -> static files from ./assets
  /favicon.ico           -> assets/favicon.ico
  NotFound / MethodNotAllowed -> render.Error (Gomponents error page)
```

### Handler wiring pattern

Every feature package exposes one of:
- `service` / `Resource` struct holding `*api.Queries` (+ `*pgxpool.Pool` when
  raw SQL/transactions are needed) and sometimes an `*openai.Client`.
- `NewService(q, conn)` constructor.
- `Routes() chi.Router` or `Router(chi.Router)` that declares paths and mounts
  in `internal/app.Service.Routes()`.

Handlers are thin: parse URL/form params, call sqlc queries or service
functions, render with `layout.Layout(l, title, node).Render(w)` or
`render.Error(w, err, status)`.

### Middleware chain (authenticated routes)

1. `auth.Provider` — reads `kh_session` cookie, looks up user via
   `UserBySessionKey`, refreshes cookie (1 year expiry), stores user in context.
   Missing/invalid session saves `redirect` cookie and redirects to `/welcome`.
2. `become.Provider` — if admin user has `BecomeUserID`, swaps context user for
   the impersonated user.
3. `layout.Provider` — computes `layout.Data{User, BackgroundGradient,
   UnreadCount}` (counts undelivered deliveries) and stores in context.

Admin routes add `admin/middleware/auth.EnsureAdmin` and
`admin/middleware/background.Set(gradient.Admin)`.

---

## 4. Rendering: Gomponents + HTMX + SSE

- **No templates.** All HTML is built with `maragu.dev/gomponents`
  (`h.Div`, `g.Text`, `h.Class("nes-...")`, `g.Map`, `g.If`). Shared shell in
  `handlers/layout/gom.layout.go` loads nes.css, Press Start 2P font, htmx 2,
  hyperscript, cascading `BackgroundGradient` CSS, header, and a per-user
  `EventSource("/es/user-<id>")`.
- **HTMX-first interactions.** Forms and buttons use `hx-get/hx-post/hx-put/
  hx-delete`, `hx-target`, `hx-swap`, `HX-Trigger`, `HX-Redirect`, and
  `hx-swap-oob`. Handlers often return HTML fragments (e.g. `chatInputEl`,
  `noteEl`, `ConnectionEl`) rather than full pages.
- **Error responses** go through `render.Error`, which logs and writes an
  HTML error page with the given HTTP status.
- **SSE** via global `eventsource.SSE` (`go-sse`). Channels:
  `/es/room-<id>` for `NEW_MESSAGE`; `/es/user-<id>` for `USER_UPDATE`
  (unread counts/header refresh). Browser dispatch re-triggers HTMX fetches.
- **A little Alpine.js** is used on `/welcome` pages only.

---

## 5. Data layer

- **PostgreSQL with pgx/v5.** `*pgxpool.Pool` is passed around; sqlc-generated
  `api.Queries` handles typed CRUD. Raw ad-hoc SQL uses `pgxscan` (scany) or
  `Conn.Exec/Begin`.
- **sqlc** (`sqlc.yaml`): queries from `queries/*.sql`, schema from
  `migrations/`, output package `api` with `pgx/v5` driver. Custom Go types:
  `gradients.gradient` and `users.gradient` → `oj/gradient.Gradient`;
  `users.avatar` → `oj/avatar.Avatar`.
- **Transactions** are managed manually with `conn.Begin(ctx)`,
  `defer tx.Rollback(ctx)`, `queries.WithTx(tx)` where needed (see
  `services/room`, `chat.PostMessage`). Some legacy code uses `sqlx` (`*sqlx.DB`
  on `app.Service`, `parent.Resource`) with `?` placeholders.
- **Domain model** (core tables): `users` (parent/kid/admin/session key),
  `friends` (directed rows with `b_role`: friend/parent/child), `kids_parents`,
  `sessions`, `codes`/`kids_codes` (email OTP), `rooms`/`room_users`/`messages`/
  `deliveries` (DM chat + notifications), `bots`/`threads`/`bot_messages`,
  `quizzes`/`questions`/`responses`/`attempts`, `chess_matches`,
  `postcards`, `notes`, `images`, `gradients`, `music_tracks`,
  `chat_completions`, plus River's job tables.
- Migrations are `001..011`; River migration is `010_river.sql`.

---

## 6. Background jobs (`worker/`)

- River on Postgres (`riverpgxv5`), single default queue with 1 worker.
- Global `worker.RiverClient` used by handlers/workers to enqueue.
- Enqueue helpers: `NotifyDelivery`, `NotifyFriend`, `NotifyKidFriend`.
- Workers embed `river.WorkerDefaults[Args]`, implement `Kind() string` and
  `Work(ctx, *river.Job[Args]) error`:
  - `notifydelivery`: emails recipient (or their parents if kid, null email)
    with a `/deliveries/{id}` link; skips if already `sent_at` or self-send.
  - `notifyfriend` / `notifykidfriend`: relation notifications.
  - `youtubedownload`: runs `yt-dlp` (path from `YTDLP_EXECUTABLE`, optional
    cookies), writes MP3 to `MUSIC_DOWNLOAD_PATH`, updates `music_tracks`
    status/title/uploader.
- River admin UI is exposed at `/admin/river/`.

---

## 7. Cross-cutting services & helpers

- **Email** (`services/email`): Mailgun; no-ops/logs when
  `MAILGUN_API_KEY=LOCALHOST`.
- **Storage** (`services/storage`): MinIO client from `SPACES_KEY/SECRET/
  ENDPOINT`; SSL auto-disabled when endpoint contains `:`. Also tested in
  `services/storage/storage_test.go`.
- **AI** (`internal/ai`): OpenAI client pointed at `https://api.deepseek.com/v1`
  using `DEEPSEEK_API_KEY`; used by `/bots` chat.
- **Auth/sign-in**: parents enter email → 4-digit code emailed → session created;
  kids enter username → code emailed to parents → session. Sessions stored in
  `sessions` and looked up by cookie `kh_session`.
- **Security**: all user-supplied text rendered through `md.RenderString`
  (linkify + bluemonday sanitize). Admin impersonation gated by `Admin` flag.
- **URL helpers**: `internal/link` builds resource paths; `internal/app`
  (`AbsoluteURL`) prefixes with `ROOT_URL` for email links.

---

## 8. Configuration / environment

Required/used env vars: `DATABASE_URL`, `ROOT_URL` (panic if missing), `PORT`,
`MAILGUN_DOMAIN`, `MAILGUN_API_KEY`, `MAILGUN_SENDER`, `DEV_EMAIL`,
`DEEPSEEK_API_KEY`, `SPACES_KEY`, `SPACES_SECRET`, `SPACES_ENDPOINT`,
`MUSIC_DOWNLOAD_PATH`, `YTDLP_EXECUTABLE`, `YTDLP_COOKIES_FILE`.
`.env` is loaded by the Makefile; `.env.test` is sourced for `make test`.

---

## 9. Tooling & conventions

- `make start` (air hot reload), `make build`, `make test`,
  `make generate` (sqlc), `make migrate`/`reset` (tern + local scripts),
  `make compose-up` (Postgres 2017, MinIO 9010/9011), `make deploy` (flyctl).
- CI: `.github/workflows/test.yml` runs `make test` on PRs (with MinIO service);
  `deploy.yml` runs tests then `flyctl deploy --remote-only` on pushes to `main`.
- Tests are standard `go test`; a few exist for router, app, storage, reachable,
  admin page, md, become.
- `api/*.sql.go` is generated — edit `queries/*.sql` and run `make generate`.
- Module path is `oj`, not `kable`/`github.com/...`; internal package name `oj`.
