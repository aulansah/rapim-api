# RAPIM API

RAPIM (Rapat Pimpinan TelkomGroup) is an event companion app for a company
leadership meeting. This repository is its REST API, written in Go with
**Fiber, GORM and PostgreSQL**. It serves the event content (rundown, news,
gallery, materials), runs attendance check-in with a QR code and a geofence,
collects questions for the Board of Executives with upvotes, and broadcasts
notifications, with the concerns that matter in a real backend: no
double check-in under concurrency, idempotent votes, token rotation, cache
invalidation and consistent error handling.

Visual docs: [`docs/TUTORIAL.html`](docs/TUTORIAL.html) walks through the
build commit by commit, [`docs/rapim-explainer.html`](docs/rapim-explainer.html)
explains the core concepts with diagrams, and
[`docs/INTERVIEW.md`](docs/INTERVIEW.md) collects the design decisions per
module. The clients are [rapim-web](https://github.com/aulansah/rapim-web)
(Vue 3, attendee and admin) and [rapim-app](https://github.com/aulansah/rapim-app)
(Flutter).

## Table of contents

- [Business requirements](#business-requirements)
- [Technology stack](#technology-stack)
- [Architecture](#architecture)
- [Project structure](#project-structure)
- [Database design](#database-design)
- [Getting started](#getting-started)
- [Deploying](#deploying)
- [Environment variables](#environment-variables)
- [API documentation](#api-documentation)
- [Authentication flow](#authentication-flow)
- [Attendance check-in flow](#attendance-check-in-flow)
- [Caching strategy](#caching-strategy)
- [Testing](#testing)
- [Git workflow](#git-workflow)
- [Known limitations](#known-limitations)

## Business requirements

| Module | What it does |
|---|---|
| Auth | Register, login, JWT access token, rotating refresh token, logout, role-based access (admin / attendee) |
| Profile | Own profile (partial update) and per-user settings |
| Event content | AKHLAK values, news, rundown per day, gallery, materials, feedback forms, selfie frames; admin CRUD for news, rundown and gallery |
| Ask the BoE | Ask a question, upvote / remove vote, admin answers; help FAQs |
| Attendance | Personal QR value, check-in with QR + location, attendance per session, venue location and distance |
| Notifications | Broadcast by admin, read state per user, push device registration |

Rules the code guarantees (each one has a test):

- A user cannot check in twice for the same session, even when the same QR
  is scanned several times at once.
- A check-in is accepted only with the user's own QR and, when the geofence is
  on, inside the venue radius.
- One user counts as one vote per question, however often the request is
  repeated.
- Reusing a refresh token that was already used revokes every session of that
  user.
- Attendees cannot create, change or delete content; only admins can.
- Read state of a notification belongs to one user and does not leak to
  others.

## Technology stack

| Concern | Choice | Version |
|---|---|---|
| Language | Go | 1.22+ |
| HTTP framework | Fiber | v2.52 |
| ORM | GORM + PostgreSQL driver (pgx) | v1.25 |
| Database (local) | PostgreSQL | 16 |
| Database (cloud) | Neon (serverless PostgreSQL) | — |
| Cache | Redis (go-redis v9); Upstash in the online setup | 7 |
| Auth | golang-jwt v5 (HS256), bcrypt | v5.2 |
| Configuration | Viper | v1.19 |
| Validation | go-playground/validator v10 | v10.22 |
| Logging | Uber Zap (structured) | v1.27 |
| Migrations | Plain SQL files embedded in the binary, applied under an advisory lock | — |
| Testing | `testing`, testify | — |
| API docs | Generated OpenAPI 3 + Swagger UI, interactive `/docs` page | — |
| CI | GitHub Actions with PostgreSQL and Redis service containers | — |
| Hosting | Render (API) + Neon + Upstash | — |
| Containers | Docker multi-stage build, Docker Compose | — |

Exact versions are pinned in `go.mod`.

## Architecture

A modular monolith with three layers per module:

```
HTTP request
   │
   ▼
Middleware   panic recovery → CORS → request log → rate limit (auth) → auth → role check
   │
   ▼
Handler      parse + validate input, call the service, build the response
   │
   ▼
Service      business rules and transaction boundaries
   │
   ▼
Repository   the only layer that talks to GORM / PostgreSQL
```

Key decisions:

- **Organized by module, layered inside.** `internal/attendance` holds the
  attendance handler, service, repository and DTOs. Shared infrastructure
  (config, database, cache, token, errors) lives in `internal/platform`.
- **Repositories are interfaces.** Services depend on a small interface, so
  the check-in rules are unit-tested with an in-memory fake
  (`internal/attendance/service_test.go`).
- **Manual dependency injection** in `internal/server/server.go`. Every
  dependency is visible in one file and checked by the compiler.
- **One error path.** Services return sentinel or typed errors, handlers map
  them to `httpx.AppError`, and Fiber's central error handler renders the
  JSON. Unknown errors are logged and returned as a generic 500.
- **Fail fast on bad config.** In production the API refuses to start with
  the default `JWT_SECRET` or `CORS_ORIGINS=*`.

## Project structure

```
cmd/api/main.go            entry point: config, migrations, seed, cache, server, graceful shutdown
internal/
  config/                  Viper configuration with validation
  platform/
    database/              PostgreSQL connection and migration runner (advisory lock)
    cache/                 Redis cache-aside helper, no-op fallback
    token/                 JWT issue / verify, refresh token hashing
    httpx/                 application error type and central error handler
    validation/            request validation with per-field messages
    logger/ dbx/           Zap setup, shared GORM base model
  middleware/              auth, role check, request logging
  geo/                     haversine distance, coordinate validation
  auth/ user/              register, login, refresh, logout, profile, settings
  event/                   news, rundown, gallery, materials, feedback, selfie frames
  qa/                      Ask the BoE questions, upvotes, answers, help FAQs
  attendance/              QR, geofence, check-in, attendance list, venue
  notification/            notifications, read state, push devices
  seed/                    demo data (idempotent)
  server/                  composition root, /docs page, OpenAPI spec, integration tests
migrations/                SQL migrations (embedded)
scripts/gen_openapi.py     generates internal/server/openapi.json
docs/                      tutorial, explainer, interview notes, progress, git workflow
```

## Database design

```mermaid
erDiagram
  USERS ||--|| USER_SETTINGS : has
  USERS ||--o{ REFRESH_TOKENS : has
  USERS ||--o{ DEVICES : registers
  USERS ||--o{ ATTENDANCE_RECORDS : "checks in"
  USERS ||--o{ QUESTIONS : asks
  USERS ||--o{ QUESTION_UPVOTES : votes
  USERS ||--o{ NOTIFICATION_READS : reads
  ATTENDANCE_SLOTS ||--o{ ATTENDANCE_RECORDS : "UNIQUE(user, slot)"
  QUESTIONS ||--o{ QUESTION_UPVOTES : "PK(question, user)"
  NOTIFICATIONS ||--o{ NOTIFICATION_READS : "PK(notification, user)"
  RUNDOWN_DAYS ||--o{ RUNDOWN_SESSIONS : contains

  USERS { uuid id PK
          text name
          text email UK
          text password_hash
          text role
          timestamptz deleted_at }
  REFRESH_TOKENS { uuid id PK
                   uuid user_id FK
                   text token_hash UK
                   timestamptz expires_at
                   timestamptz revoked_at }
  ATTENDANCE_SLOTS { uuid id PK
                     text title
                     int sort_order }
  ATTENDANCE_RECORDS { uuid id PK
                       uuid user_id FK
                       uuid slot_id FK
                       timestamptz checked_in_at
                       float distance_m }
  QUESTIONS { uuid id PK
              text kind
              text question
              text answer
              int upvotes }
  NOTIFICATIONS { uuid id PK
                  text title
                  text link
                  timestamptz sent_at }
  DEVICES { uuid id PK
            uuid user_id FK
            text token UK
            text platform }
```

Content tables not shown above: `news`, `gallery_items`, `feedback_forms`,
`content_files`, `selfie_frames`.

Design notes:

- **UUID primary keys** (`gen_random_uuid()`): IDs are not guessable and do
  not reveal how many records exist.
- **Times are `TIMESTAMPTZ`** and the API works in UTC; only the check-in
  label is shown in Asia/Jakarta time.
- **Soft deletes** on content tables (`deleted_at`). Attendance records,
  votes and read states are facts and are never soft-deleted.
- **Partial unique index** on `lower(email) WHERE deleted_at IS NULL`: email
  is case-insensitive and a deleted account does not block re-registering.
- **Composite keys as guards**: `UNIQUE(user_id, slot_id)` on attendance,
  `PRIMARY KEY(question_id, user_id)` on votes and
  `PRIMARY KEY(notification_id, user_id)` on reads. The database, not the
  application, makes these operations idempotent.
- **`questions.upvotes` is denormalized** and updated in the same transaction
  as the vote row, so the list can be sorted without `COUNT(*)`.
- **CHECK constraints** (`upvotes >= 0`, valid roles, kinds and platforms)
  are the last line of defence if application code is ever wrong.

## Getting started

### With Docker Compose (recommended)

```bash
docker compose up --build -d
curl http://localhost:8080/api/health
```

This starts the API, PostgreSQL 16 and Redis. On startup the API runs the
migrations and, with `SEED=true`, fills an empty database with demo data and
two accounts (password `rapim12345`): `auldy@rapim.test` (attendee) and
`admin@rapim.test` (admin).

- API: <http://localhost:8080/api>
- Interactive docs (with a demo login button): <http://localhost:8080/docs>
- Swagger UI: <http://localhost:8080/swagger>

To start the web app as well (the `rapim-web` folder must sit next to this
one): `docker compose --profile web up --build`, then open
<http://localhost:5173>.

### Without Docker

Requires Go 1.22+, PostgreSQL 16 and (optionally) Redis.

```bash
cp .env.example .env      # adjust DATABASE_URL if needed
go mod tidy               # first time only: downloads modules, fills go.sum
docker compose up -d db redis
go run ./cmd/api          # migrates, seeds, starts on :8080
```

### Full online development (no local services)

Only the API runs on the laptop; PostgreSQL and Redis are hosted:

| Service | Online |
|---|---|
| PostgreSQL | Neon free plan, **direct** connection string (not `-pooler`), `sslmode=require` |
| Redis | Upstash free database (`rediss://`) |

```bash
cp .env.production.example .env   # fill the Neon and Upstash values, set APP_ENV=development
go run ./cmd/api
```

Integration tests always use containers (CI) or a local PostgreSQL: they drop
and recreate the schema, so never point `TEST_DATABASE_URL` at an online
database.

### Production build

```bash
docker build -t rapim-api .   # minimal Alpine image, runs as non-root, with HEALTHCHECK
```

In production set `APP_ENV=production`, a strong `JWT_SECRET`, explicit
`CORS_ORIGINS`, and `PROXY_HEADER=X-Forwarded-For` when the API runs behind a
proxy.

## Deploying

`render.yaml` is a [Render Blueprint](https://render.com/docs/blueprint-spec)
that creates the API from the Dockerfile, with a generated `JWT_SECRET` and
`autoDeploy` turned off:

1. Neon: create a project (region Singapore), disable connection pooling and
   copy the connection string.
2. Upstash: create a Redis database (region ap-southeast-1) and copy the
   `rediss://` URL.
3. Push this repo to GitHub.
4. Render dashboard: **New → Blueprint**, select the repo, and enter
   `DATABASE_URL`, `REDIS_URL` and `CORS_ORIGINS`.
5. Render: **Settings → Deploy Hook**, copy the URL and save it as the GitHub
   secret `RENDER_DEPLOY_HOOK_URL`. From then on, every push to `master` that
   passes CI is deployed.

The free plan sleeps after 15 minutes without traffic; the first request
after that takes about a minute. Open `/api/health` before a demo.

## Environment variables

| Variable | Default | Description |
|---|---|---|
| `APP_ENV` | `development` | `production` enables strict config checks |
| `PORT` | `8080` | HTTP port |
| `DATABASE_URL` | `postgres://rapim:rapim@localhost:5432/rapim?sslmode=disable` | PostgreSQL connection |
| `REDIS_URL` | empty | Redis URL; empty runs without cache |
| `JWT_SECRET` | dev value | HS256 secret; at least 32 characters in production |
| `ACCESS_TTL` / `REFRESH_TTL` | `15m` / `720h` | Token lifetimes |
| `CORS_ORIGINS` | `*` | Allowed origins; must not be `*` in production |
| `PROXY_HEADER` | empty | Header carrying the client IP behind a proxy (`X-Forwarded-For`) |
| `AUTO_MIGRATE` | `true` | Apply migrations on startup |
| `SEED` | `false` | Fill an empty database with demo data |
| `GEOFENCE_ENABLED` | `true` | Require check-in inside the venue radius |
| `VENUE_NAME` `VENUE_LAT` `VENUE_LNG` `VENUE_RADIUS_M` | Telkom Landmark Tower, `-6.230515`, `106.818002`, `300` | Venue and geofence radius |

See `.env.example` (local) and `.env.production.example` (online).

## API documentation

The contract is in `internal/server/openapi.json`, served at `/openapi.json`
and rendered by Swagger UI at `/swagger`. `/docs` is a hand-made page with a
form per endpoint, a **Send** button, **Copy cURL** and a demo login. The spec
is generated by `scripts/gen_openapi.py`; `TestOpenAPIMatchesRoutes` fails
when a route is missing from the spec or the spec lists a route that does not
exist.

Access: **P** public, **U** authenticated, **A** admin. All paths start with `/api`.

| Method | Path | Access |
|---|---|---|
| GET | `/health` | P |
| POST | `/auth/register`, `/auth/login`, `/auth/refresh`, `/auth/logout` | P |
| GET, PATCH | `/profile` | U |
| GET, PUT | `/settings` | U |
| GET | `/akhlak`, `/news`, `/news/{id}`, `/rundown`, `/gallery?day=`, `/content`, `/feedback`, `/selfie/frames`, `/help` | U |
| POST, PUT, DELETE | `/news`, `/news/{id}` | A |
| POST | `/rundown/days`, `/rundown/days/{id}/sessions` | A |
| DELETE | `/rundown/sessions/{id}` | A |
| POST | `/gallery` | A |
| GET, POST | `/askboe` | U |
| POST, DELETE | `/askboe/{id}/upvote` | U |
| PUT | `/askboe/{id}/answer` | A |
| GET | `/presence`, `/attendance`, `/location`, `/location/distance?lat=&lng=` | U |
| POST | `/presence/checkin` | U |
| GET | `/notifications` | U |
| POST | `/notifications` | A |
| PATCH | `/notifications/{id}/read` | U |
| POST | `/devices` | U |
| DELETE | `/devices/{token}` | U (owner) |

### Response format

Successful responses return the resource or list directly:

```json
[{ "id": "8c1d…", "tag": "Update", "title": "Perubahan Ruangan Sesi Panel", "timestamp": "2024-11-02T02:30:00Z" }]
```

Errors share one shape:

```json
{ "code": "validation_failed", "error": "validation failed", "details": { "email": "must be a valid email" } }
```

| Status | Code | When |
|---|---|---|
| 400 | `bad_request` | Malformed body or query |
| 401 | `unauthorized` | Missing, invalid or expired token; wrong email or password |
| 403 | `forbidden` | Valid token, insufficient role |
| 404 | `not_found` | Missing resource, malformed ID, unknown route |
| 409 | `conflict` | Email already registered |
| 422 | `validation_failed` | Field validation failed (`details` per field) |
| 429 | `rate_limited` | Too many login attempts |
| 500 | `internal` | Unexpected error (details only in logs) |

### Example requests

```bash
BASE=http://localhost:8080/api

# Log in as the seeded attendee
TOKEN=$(curl -s -X POST $BASE/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"auldy@rapim.test","password":"rapim12345"}' | jq -r .accessToken)

curl -s $BASE/rundown -H "Authorization: Bearer $TOKEN" | jq '.[0].sessions[0]'

# Ask a question and upvote it (repeat the upvote: the count stays 1)
Q=$(curl -s -X POST $BASE/askboe -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{"question":"Kapan hasil RAPIM dibagikan?"}' | jq -r .id)
curl -s -X POST $BASE/askboe/$Q/upvote -H "Authorization: Bearer $TOKEN" | jq .upvotes

# Check in at the venue with the personal QR value
QR=$(curl -s $BASE/presence -H "Authorization: Bearer $TOKEN" | jq -r .qrValue)
curl -s -X POST $BASE/presence/checkin -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d "{\"qrValue\":\"$QR\",\"lat\":-6.2306,\"lng\":106.8181}" | jq '{success, code, message}'
```

## Authentication flow

```mermaid
sequenceDiagram
  participant C as Client
  participant A as API
  participant D as PostgreSQL
  C->>A: POST /api/auth/login (email, password)
  A->>D: find user, compare bcrypt hash
  A->>D: store SHA-256(refresh token)
  A-->>C: access token (JWT, 15m) + refresh token (opaque, 30d)
  C->>A: GET /api/profile (Authorization: Bearer access)
  A-->>C: 200 (signature + expiry verified, no DB lookup)
  C->>A: POST /api/auth/refresh (refresh token)
  A->>D: UPDATE … SET revoked_at WHERE token_hash = ? AND revoked_at IS NULL RETURNING
  A-->>C: new access + refresh token
  C->>A: POST /api/auth/logout (refresh token)
  A->>D: revoke token
```

- The **access token** is a stateless JWT (HS256). The accepted algorithm is
  pinned, and issuer and expiry are verified (`alg: none` and HS512 are
  rejected in tests).
- The **refresh token** is 256 random bits. Only its SHA-256 hash is stored.
- Every refresh **rotates** the token in one atomic statement: of several
  concurrent refreshes with the same token, exactly one wins. Presenting an
  already-used token is treated as theft and revokes all of that user's
  sessions.
- Login returns the same error, in the same time, for an unknown email and a
  wrong password (bcrypt runs against a dummy hash).
- The role is never taken from the request: registration always creates an
  attendee.

## Attendance check-in flow

```mermaid
stateDiagram-v2
  [*] --> CheckQR: POST /api/presence/checkin
  CheckQR --> Rejected: invalid_qr
  CheckQR --> CheckLocation: QR belongs to the user
  CheckLocation --> Rejected: location_required
  CheckLocation --> CheckRadius: lat/lng present and valid
  CheckRadius --> Rejected: outside_geofence (with distance)
  CheckRadius --> Write: haversine distance ≤ radius
  Write --> Rejected: nothing_pending
  Write --> Present: INSERT attendance_records
  Present --> [*]
  Rejected --> [*]
```

Validation runs from the cheapest check to the most expensive, so an invalid
QR never reaches the database. A rejection is an expected outcome, so the API
answers `200` with `success: false` and a machine-readable `code`; the app and
the web switch on that code.

The write picks the user's first session without a record and inserts it.
`UNIQUE(user_id, slot_id)` decides races: two simultaneous scans may choose
the same session, but only one insert succeeds and the other retries with the
next session. Six parallel scans for three sessions produce exactly three
check-ins (`TestConcurrentCheckInsNeverDoubleBook`).

The geofence is a soft control: the location comes from the device and can be
spoofed. `GEOFENCE_ENABLED=false` turns it off for demos.

## Caching strategy

Cache-aside with Redis; PostgreSQL remains the source of truth.

| Data | Key | TTL | Invalidation |
|---|---|---|---|
| News list | `event:news` | 5 min | Every admin write deletes all `event:*` keys |
| Rundown | `event:rundown` | 5 min | Same |
| Gallery per day | `event:gallery:{day}` | 5 min | Same |
| Feedback, materials | `event:feedback`, `event:content` | 5 min | Same |

Keys are removed with `SCAN`, not `KEYS`, so Redis is never blocked. If Redis
is unavailable at startup the API runs without a cache; if it fails later,
reads fall back to PostgreSQL and requests still succeed.

## Testing

```bash
make test       # unit and contract tests, no external services
make test-int   # all tests against PostgreSQL and Redis from Docker Compose, with -race
```

| Layer | Location | What is covered |
|---|---|---|
| Contract | `internal/server/openapi_test.go` | Every Fiber route is in the OpenAPI spec and vice versa |
| Unit | `internal/platform/token` | JWT verification: tampering, expiry, wrong secret, `alg: none`, HS512 |
| Unit | `internal/attendance` | Check-in rules as a table, own QR only, typed geofence error, distance (in-memory fake) |
| Unit | `internal/geo`, `internal/config` | Haversine, coordinate validation, defaults, overrides, production refusal |
| Integration | `internal/server/integration_test.go` | Every module through the real router, PostgreSQL, migrations and Redis |

Integration tests worth reading first:

- `TestConcurrentCheckInsNeverDoubleBook` — six parallel scans for three
  sessions; exactly three check-ins.
- `TestConcurrentRefreshOnlyOneWins` — six parallel refreshes with one token;
  exactly one succeeds.
- `TestAskBoeAndUpvotes` — ten parallel upvotes from one user count once.
- `TestRedisCacheInvalidation` — a direct database write stays hidden while
  the cache is warm; a write through the API is visible immediately.
- `TestRateLimitPerClientBehindProxy` — behind a proxy the login limit is
  counted per client, not for everyone at once.

Integration tests read `TEST_DATABASE_URL` and `TEST_REDIS_URL` and are
skipped when they are not set. They drop and recreate the schema, so never
point them at a database you care about. CI runs them on every push with
PostgreSQL and Redis service containers.

## Git workflow

- `master` — releases, tagged `vX.Y.Z`; CI deploys it to Render.
  `qa` — testing before a release. `dev` — integration branch.
- One `feature/<name>` branch per change, created from `dev` and merged back
  with `--no-ff`: `feature/foundation`, `feature/authentication`,
  `feature/event-content`, `feature/ask-boe`, `feature/attendance`,
  `feature/notifications`, `feature/swagger`, `feature/ci`, …
- Releases are promoted `dev → qa → master`. Details in
  [`docs/GIT_WORKFLOW.md`](docs/GIT_WORKFLOW.md).
- Commits follow [Conventional Commits](https://www.conventionalcommits.org):

```
feat(auth): add register, login and refresh-token rotation
feat(attendance): add QR + geofence check-in that never double-books a slot
feat(server): read the client IP from a trusted proxy header
test(attendance): cover check-in rules with a fake repository
ci: deploy to Render after tests pass on master
```

## Known limitations

Deliberate scope cuts, and what a next iteration would add:

- **Push notifications are not sent.** Notifications are stored and devices
  are registered, but delivery goes through `LogPusher`; an FCM
  implementation of the `Pusher` interface would send them.
- **The attendance QR is static per user.** A signed, rotating token per
  session would stop a shared screenshot from working.
- **The geofence trusts the device location.** It is a soft control, not
  proof of presence.
- **Access tokens cannot be revoked** before they expire (15 minutes). A
  Redis deny-list would close that window.
- **The login rate limit is in memory**, per instance. Several instances
  would need a Redis-backed limiter.
- **Gallery and materials take URLs**, there is no file upload yet.
- **No cache stampede protection.** `singleflight` or TTL jitter would help
  under heavy load.
