# Git workflow

Branch: `main` (stabil) <- `develop` <- `feature/*`.

| Branch | Isi |
|---|---|
| `feature/foundation` | config, logger, error handler, database + migrasi |
| `feature/authentication` | user, auth, JWT, refresh rotation |
| `feature/event-content` | news, rundown, gallery, feedback, content + Redis cache |
| `feature/ask-boe` | pertanyaan + upvote |
| `feature/attendance` | presensi, geofence, lokasi |
| `feature/notifications` | notifikasi + device token |
| `feature/seed-docs` | data demo + halaman `/docs` |
| `feature/testing` | test integrasi, Docker, Makefile |
| `feature/swagger` | OpenAPI + Swagger UI + test kontrak |
| `feature/ci` | GitHub Actions |
| `docs/*` | README, interview, tutorial |

Commit mengikuti Conventional Commits, contoh:

```
feat(auth): rotate refresh tokens and revoke family on reuse
fix(user): map Settings to user_settings table
test(attendance): cover concurrent check-ins with -race
docs(readme): add ERD and check-in flow
chore(docker): run as non-root user
```

Alur: buat `feature/*` dari `develop` -> PR ke `develop` -> rilis lewat PR `develop` -> `main`.
