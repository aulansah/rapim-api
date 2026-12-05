# rapim-api

REST API untuk app **RAPIM TelkomGroup** (event companion): jadwal rundown, berita, galeri,
Ask the BoE, presensi QR + geofence, notifikasi. Dibangun dengan gaya yang sama seperti
`rombong-api`: **modular monolith + clean architecture**, Go, Fiber, GORM, PostgreSQL, Redis, JWT.

Repo terkait: [`rapim-web`](../rapim-web) (Vue 3, peserta + admin) dan `rapim_app` (Flutter).

> Menggantikan `rapim_backend` lama (stdlib + data in-memory). Bentuk JSON dan path `/api/...`
> dipertahankan, jadi app Flutter tinggal menambah login.

## Tech stack

| Kebutuhan | Pilihan |
|---|---|
| HTTP framework | Fiber v2 |
| ORM / DB | GORM + PostgreSQL 16 (UUID, soft delete, migrasi SQL) |
| Cache | Redis (cache-aside; app tetap jalan tanpa Redis) |
| Auth | JWT access token (15 menit) + refresh token rotasi (di-hash di DB), bcrypt |
| Config | Viper (env / `.env`) |
| Validasi | go-playground/validator (error per field) |
| Log | Zap |
| Test | `testing` + testify, integrasi memakai Postgres + Redis asli |
| Dokumentasi API | OpenAPI 3 (`/openapi.json`) + Swagger UI (`/swagger`) + halaman interaktif `/docs` |
| CI | GitHub Actions: gofmt, vet, sinkron OpenAPI, test `-race` dengan Postgres + Redis, docker build |
| Deploy | Dockerfile multi-stage + Docker Compose |

## Cara menjalankan

```bash
# 1. Semua lewat Docker (paling mudah): db + redis + api, data demo otomatis
docker compose up --build
# buka http://localhost:8080/docs (interaktif) atau http://localhost:8080/swagger

# backend + web Vue sekaligus (rapim-web harus ada di folder sebelah)
docker compose --profile web up --build   # web: http://localhost:5173

# 2. Tanpa Docker untuk API-nya (Postgres & Redis tetap dari Docker)
docker compose up -d db redis
cp .env.example .env
make run            # go mod tidy + go run ./cmd/api
```

Akun demo (password `rapim12345`): `auldy@rapim.test` (peserta), `admin@rapim.test` (admin).

> `go.sum` sengaja tidak disertakan: jalankan `go mod tidy` (otomatis lewat `make run`, `make test-int`
> dan Dockerfile) satu kali di mesinmu.

## Arsitektur

```
cmd/api/main.go            entry point: config -> db -> migrate -> seed -> cache -> server -> graceful shutdown
internal/
  config/                  Viper + validasi (production menolak secret lemah)
  platform/                infrastruktur umum: database, cache, token(JWT), httpx(error), validation, logger, dbx
  middleware/              Auth (JWT), RequireRole, RequestLog
  user/ auth/ event/ qa/ attendance/ notification/     <- modul fitur
  server/                  composition root: merakit repository -> service -> handler
  seed/                    data demo (idempotent)
migrations/                SQL up-migration, di-embed ke binary
```

Setiap modul memakai pola yang sama: **handler (HTTP) -> service (aturan bisnis) -> repository (interface + GORM)**.
Service tidak tahu Fiber, handler tidak tahu SQL; karena repository berupa interface, service dites dengan fake
tanpa database (lihat `attendance/service_test.go`).

### ERD

```mermaid
erDiagram
  users ||--|| user_settings : has
  users ||--o{ refresh_tokens : owns
  users ||--o{ devices : registers
  users ||--o{ attendance_records : checks_in
  users ||--o{ question_upvotes : votes
  users ||--o{ notification_reads : reads
  users ||--o{ questions : asks
  attendance_slots ||--o{ attendance_records : "UNIQUE(user,slot)"
  questions ||--o{ question_upvotes : "PK(question,user)"
  notifications ||--o{ notification_reads : "PK(notification,user)"
  rundown_days ||--o{ rundown_sessions : contains
  users { uuid id PK
          text email "unik, case-insensitive"
          text role "attendee|admin" }
  news { uuid id PK }
  gallery_items { uuid id PK }
  feedback_forms { uuid id PK }
  content_files { uuid id PK }
  selfie_frames { uuid id PK }
```

Tabel konten memakai **soft delete** (`deleted_at`); tabel relasi (`*_reads`, `question_upvotes`,
`attendance_records`) memakai primary/unique key gabungan sebagai penjaga idempotensi.

## Endpoint

Dokumentasi interaktif ada di **`/docs`** (isi parameter, kirim, salin cURL) dan **`/swagger`** (Swagger UI dari
`/openapi.json`). Spec dibuat oleh `scripts/gen_openapi.py`; test `TestOpenAPIMatchesRoutes` gagal kalau ada route
Fiber yang belum terdokumentasi (atau sebaliknya), jadi spec tidak bisa diam-diam basi.
Semua selain `/api/health` dan `/api/auth/*` butuh `Authorization: Bearer <accessToken>`.

| Grup | Endpoint |
|---|---|
| Umum | `GET /api/health` |
| Auth | `POST /api/auth/register`, `/login`, `/refresh`, `/logout` |
| Profil | `GET/PATCH /api/profile`, `GET/PUT /api/settings` |
| Konten | `GET /api/akhlak`, `/news`, `/news/{id}`, `/rundown`, `/gallery?day=`, `/content`, `/feedback`, `/selfie/frames`, `/help` |
| Ask the BoE | `GET/POST /api/askboe`, `POST/DELETE /api/askboe/{id}/upvote` |
| Presensi | `GET /api/presence`, `POST /api/presence/checkin`, `GET /api/attendance`, `GET /api/location`, `GET /api/location/distance` |
| Notifikasi | `GET /api/notifications`, `PATCH /api/notifications/{id}/read`, `POST /api/devices`, `DELETE /api/devices/{token}` |
| Admin | `POST/PUT/DELETE /api/news`, `POST /api/rundown/days`, `POST /api/rundown/days/{id}/sessions`, `DELETE /api/rundown/sessions/{id}`, `POST /api/gallery`, `PUT /api/askboe/{id}/answer`, `POST /api/notifications` |

Error selalu berbentuk `{"code": "...", "error": "pesan", "details": {...}}` (422 membawa pesan per field).

## Alur penting

**Auth.** Login -> access token (JWT HS256, 15 menit) + refresh token acak. Hanya *hash* refresh token yang disimpan.
`/auth/refresh` memakai refresh token satu kali (rotasi, satu `UPDATE ... RETURNING` atomik); memakai ulang token
yang sudah terpakai dianggap pencurian dan **mencabut semua sesi** user itu. Login yang gagal selalu membandingkan
hash (walau email tidak ada) supaya waktu responsnya sama.

**Check-in presensi.** `POST /api/presence/checkin` memvalidasi berurutan, dari yang paling murah:
QR milik user -> lokasi ada & valid -> jarak haversine <= radius venue -> tulis ke DB. Penolakan adalah hasil normal,
jadi tetap `HTTP 200` dengan `success:false` + `code` (`invalid_qr`, `location_required`, `outside_geofence`,
`nothing_pending`). Penulisan memakai `UNIQUE(user_id, slot_id)`; dua scan bersamaan tidak bisa mengambil slot yang sama
(yang kalah mengulang dan mengambil slot berikutnya).

**Cache.** Endpoint konten dibaca lewat cache-aside Redis (TTL 5 menit). Setiap tulisan admin menghapus prefix `event:`.
Jika Redis mati, request tetap berhasil (langsung ke DB).

## Versi lokal dan online

| | Lokal | Online |
|---|---|---|
| API | Docker Compose / `go run` | Render (Docker, `render.yaml`) |
| PostgreSQL | container `db` | Neon (connection string **direct**, `sslmode=require`) |
| Redis | container `redis` | Upstash (`rediss://`) |
| Web | Vite dev server / nginx | Vercel (`rapim-web/vercel.json` meneruskan `/api` ke Render) |
| App Flutter | `http://10.0.2.2:8080` | `--dart-define=API_BASE_URL=https://<service>.onrender.com` |

Alur deploy: push ke `master` → GitHub Actions menjalankan test dan build Docker → job `deploy` memanggil
*deploy hook* Render (secret `RENDER_DEPLOY_HOOK_URL`). `autoDeploy` di Render dimatikan supaya hanya kode yang
lulus test yang dirilis. Contoh nilai environment: `.env.production.example`.

Catatan versi online gratis: layanan Render tidur setelah 15 menit tanpa trafik (permintaan pertama sekitar satu menit),
dan Neon menghentikan compute setelah 5 menit tanpa aktivitas. Buka `/api/health` lebih dulu sebelum demo.
Gunakan connection string Neon yang **direct**, bukan `-pooler`, karena migrasi memakai advisory lock tingkat sesi.

## Environment variable

Lihat `.env.example`. Yang penting: `DATABASE_URL`, `REDIS_URL` (kosong = tanpa cache), `PROXY_HEADER` (isi `X-Forwarded-For` di belakang reverse proxy agar rate limit dihitung per klien), `JWT_SECRET`
(production wajib >= 32 karakter, config menolak start kalau lemah), `GEOFENCE_ENABLED`, `VENUE_*`, `SEED`.

## Testing

```bash
make test        # unit test (integrasi otomatis di-skip)
make test-int    # semua test dengan Postgres + Redis dari Docker, plus -race
```

- **Kontrak**: semua route terdaftar = semua operasi di OpenAPI (tanpa DB).
- **Unit** (tanpa DB): aturan check-in (tabel kasus), JWT (alg none, kedaluwarsa, kunci salah, HS512), config, haversine.
- **Integrasi** (Postgres asli, `app.Test` tanpa membuka port): alur auth, rotasi + deteksi pemakaian ulang, refresh
  bersamaan hanya satu yang menang, RBAC admin, soft delete benar-benar menyisakan baris, invalidasi cache Redis,
  upvote idempoten (10 request paralel = 1 suara), check-in paralel tidak double-book, notifikasi per user, device upsert.

## Dokumen lain

- [`docs/INTERVIEW.md`](docs/INTERVIEW.md) — keputusan desain, alternatif, bug umum, dan pertanyaan interview per modul.
- [`docs/PROGRESS.md`](docs/PROGRESS.md) — checklist progres dan hal yang sengaja belum dikerjakan.
- [`docs/GIT_WORKFLOW.md`](docs/GIT_WORKFLOW.md) — branch dan Conventional Commits.
- [`docs/TUTORIAL.html`](docs/TUTORIAL.html) — tutorial lengkap dari buka VS Code sampai backend, web, dan app jalan.
- [`docs/rapim-explainer.html`](docs/rapim-explainer.html) — penjelasan visual (versi backend lama; alur konsepnya masih relevan).
