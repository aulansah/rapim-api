# Progress

## Selesai
- [x] Fondasi: config (Viper), logger (Zap), error handler terpusat, validator, graceful shutdown
- [x] Database: GORM + PostgreSQL, UUID, soft delete, migrasi SQL ter-embed + advisory lock
- [x] Auth: register, login, JWT access, refresh rotasi + deteksi reuse, logout, rate limit, bcrypt
- [x] User: profil (PATCH parsial), settings per user
- [x] Event: news (CRUD admin, soft delete), rundown, gallery, feedback, content, selfie, akhlak + cache Redis
- [x] Ask the BoE & Help: pertanyaan, upvote idempoten (counter + tabel suara), jawaban admin
- [x] Attendance: QR per user, geofence haversine, check-in atomik anti double-book, lokasi & jarak
- [x] Notification: broadcast, status baca per user, device token (upsert), `Pusher` interface (log)
- [x] Seed data demo (idempotent), halaman `/docs` interaktif dengan Login demo
- [x] Test: unit + integrasi (Postgres + Redis asli), dijalankan dengan `-race`
- [x] Docker (multi-stage, non-root, healthcheck) + Compose (opsional service `web`)
- [x] OpenAPI 3 + Swagger UI (`/swagger`) + test kontrak route ↔ spec
- [x] GitHub Actions CI (gofmt, vet, OpenAPI sync, test -race dengan Postgres + Redis, docker build)
- [x] rapim-web (Vue 3): peserta + admin, diuji end-to-end di browser terhadap backend asli
- [x] Riwayat Git: main / develop / feature/* dengan Conventional Commits
- [x] Tutorial HTML (`docs/TUTORIAL.html`)
- [x] Versi online: Render (API) + Neon (PostgreSQL) + Upstash (Redis) + Vercel (web), deploy lewat CI
- [x] Rate limit per klien di belakang reverse proxy (`PROXY_HEADER`)

## Belum / sengaja ditunda
- [ ] Kirim push FCM sungguhan (sekarang `LogPusher`; tinggal implement `Pusher` dengan firebase admin SDK)
- [ ] QR bertanda tangan & berputar (sekarang QR deterministik per user, cukup untuk demo)
- [ ] Upload file/foto (galeri & materi masih berupa URL)
- [ ] Rate limit terdistribusi (sekarang in-memory per instance)
- [ ] iOS Live Activities

## Catatan verifikasi
Semua test di atas dijalankan pada Postgres 16 dan Redis lokal. Kode Flutter tidak bisa dikompilasi di
lingkungan pembuatan, jadi `flutter analyze` perlu dijalankan di laptopmu.
