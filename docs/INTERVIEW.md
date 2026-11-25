# Persiapan interview per modul

Format tiap modul: **keputusan**, **alternatif**, **bug yang sering muncul**, lalu pertanyaan + contoh jawaban.

---

## 1. Arsitektur & fondasi

**Keputusan.** Modular monolith: satu binary, satu database, tapi tiap fitur (`auth`, `event`, `qa`, `attendance`, `notification`)
punya handler → service → repository sendiri. `server.New` adalah composition root, satu-satunya tempat yang tahu semua modul.

**Alternatif.** Microservices (terlalu mahal untuk tim kecil: deploy, tracing, transaksi terdistribusi); satu paket besar
(cepat di awal, tapi cepat jadi spaghetti).

**Bug umum.** Handler langsung memanggil GORM (logika bisnis tidak bisa dites tanpa DB); import melingkar antar modul;
`panic` karena nil pointer saat dependency lupa di-wire.

**Q&A**
1. *Kenapa modular monolith?* — Batas modul sudah jelas tapi tidak perlu bayar biaya operasional microservices. Kalau suatu modul
   perlu discale terpisah, batasnya sudah ada (interface repository) sehingga mudah dipisah.
2. *Apa gunanya repository berupa interface?* — Service bergantung pada abstraksi, jadi dites memakai fake tanpa database
   (`attendance/service_test.go`), dan implementasi GORM bisa diganti tanpa menyentuh bisnis.
3. *Kenapa error terpusat (`AppError` + `ErrorHandler`)?* — Service mengembalikan error domain (sentinel/typed), handler memetakan
   ke HTTP. Semua error keluar dengan bentuk JSON yang sama, dan error tak terduga jadi 500 tanpa membocorkan detail.
4. *Kenapa migrasi SQL, bukan `AutoMigrate` GORM?* — Skema jadi eksplisit dan bisa direview (CHECK, partial index, FK, unique
   key gabungan). `AutoMigrate` tidak bisa menghapus kolom dan hasilnya sulit diprediksi di production. Runner kita memakai
   advisory lock supaya dua replika tidak migrasi bersamaan.
5. *Bagaimana graceful shutdown bekerja?* — Menangkap SIGTERM, memanggil `ShutdownWithTimeout(10s)` sehingga request berjalan
   selesai dulu sebelum proses berhenti; penting saat rolling deploy di Kubernetes/OpenShift.
6. *Kenapa config production menolak start dengan secret lemah?* — Gagal cepat lebih baik daripada berjalan dengan
   `JWT_SECRET` default dan CORS `*` di production.

---

## 2. Auth (`internal/auth`, `internal/user`)

**Keputusan.** Access token JWT pendek (15 menit) + refresh token acak yang disimpan sebagai hash SHA-256 dan dirotasi tiap dipakai.
Role tidak pernah diambil dari request register.

**Alternatif.** Session cookie + Redis (mudah dicabut, tapi stateful dan kurang cocok untuk mobile); JWT panjang tanpa refresh
(tidak bisa dicabut); RS256 (berguna kalau banyak layanan memverifikasi, di sini HS256 cukup).

**Bug umum.** Menerima `alg: none` atau algoritma lain; menyimpan refresh token mentah; membandingkan password dengan `==`;
membedakan pesan "email tidak ada" vs "password salah" (user enumeration); lupa batas 72 byte bcrypt.

**Q&A**
1. *Kenapa refresh token di-hash di database?* — Kalau tabel bocor, penyerang tidak bisa memakai tokennya. Sama alasannya dengan
   password. Token acak 32 byte sudah cukup entropi, jadi SHA-256 cukup (tidak perlu bcrypt yang lambat).
2. *Apa itu rotasi refresh token dan reuse detection?* — Tiap refresh menghabiskan token lama dan memberi yang baru. Kalau token
   yang sudah dipakai muncul lagi, kemungkinan dicuri, jadi semua sesi user dicabut. Atomik lewat satu
   `UPDATE ... WHERE revoked_at IS NULL RETURNING`; tes `TestConcurrentRefreshOnlyOneWins` membuktikan hanya satu dari enam request
   paralel yang menang.
3. *Bagaimana mencegah user enumeration?* — Pesan error sama, dan saat email tidak ada tetap menjalankan bcrypt terhadap hash
   dummy supaya waktu respons tidak membocorkan keberadaan email.
4. *Kenapa `jwt.WithValidMethods([]string{"HS256"})`?* — Mencegah serangan algorithm confusion / `alg: none`. Dites untuk `none` dan HS512.
5. *Bagaimana access token yang sudah beredar dicabut?* — Tidak bisa sebelum kedaluwarsa (kelemahan JWT stateless), makanya TTL 15 menit.
   Kalau butuh instan: denylist `jti` di Redis atau cek `token_version` per user.
6. *Kenapa password dibatasi maks 72 karakter?* — bcrypt hanya membaca 72 byte pertama; tanpa batas, dua password panjang yang
   berbeda di belakang bisa dianggap sama.

7. *Bagaimana rate limit login bekerja saat API berada di belakang reverse proxy (Render, nginx)?* — Semua request
   terlihat datang dari IP proxy, sehingga tanpa konfigurasi semua pengguna berbagi satu kuota. Dengan `PROXY_HEADER=X-Forwarded-For`
   Fiber membaca IP klien dari header itu (dites di `TestRateLimitPerClientBehindProxy`). Header ini hanya boleh dipercaya
   jika proxy yang kita kendalikan menimpanya; kalau API terbuka langsung ke internet, klien bisa memalsukannya.
---

## 3. Event content + Redis (`internal/event`)

**Keputusan.** Cache-aside di service: baca dari Redis, kalau miss ambil dari DB lalu simpan 5 menit. Tulisan admin menghapus
semua key berprefix `event:`. Soft delete lewat `gorm.DeletedAt`.

**Alternatif.** Write-through (lebih rumit); TTL saja tanpa invalidasi (data basi sampai 5 menit setelah admin mengubah);
HTTP cache/ETag (menghemat bandwidth, bukan beban DB).

**Bug umum.** Cache stampede; lupa invalidasi di salah satu jalur tulis; `KEYS *` yang memblok Redis (kita memakai `SCAN`);
Redis mati membuat API ikut mati; slice kosong terserialisasi jadi `null`.

**Q&A**
1. *Apa itu cache-aside?* — Aplikasi sendiri yang mengelola cache: cek cache → miss → DB → isi cache. Cocok untuk data baca-berat
   seperti rundown dan berita.
2. *Apa yang terjadi kalau Redis mati?* — `Remember` mengabaikan error cache dan langsung memanggil loader; di `main`, kalau Redis tidak
   bisa dihubungi saat start, kita pakai `Noop`. Cache adalah optimasi, bukan dependensi kritis.
3. *Kenapa soft delete? Apa risikonya?* — Data bisa dipulihkan dan ada jejak audit. Risiko: lupa filter `deleted_at` (GORM menambahkannya
   otomatis), unique index harus partial (`WHERE deleted_at IS NULL`) seperti pada email, dan data menumpuk.
4. *Bagaimana membuktikan invalidasi bekerja?* — `TestRedisCacheInvalidation`: insert langsung ke DB tidak terlihat selama cache hangat
   (membuktikan cache dipakai), tetapi menulis lewat API langsung terlihat (membuktikan invalidasi).
5. *Apa itu cache stampede dan solusinya?* — Banyak request memicu reload bersamaan saat key kedaluwarsa. Solusi: `singleflight`,
   TTL acak (jitter), atau refresh di latar belakang. Belum diterapkan karena beban acara kecil.
6. *Kenapa `DeletePrefix` memakai SCAN?* — `KEYS` bersifat O(N) dan memblok Redis single-thread; `SCAN` bertahap.

---

## 4. Ask the BoE (`internal/qa`)

**Keputusan.** Suara disimpan di `question_upvotes` dengan primary key `(question_id, user_id)` dan counter `upvotes` didenormalisasi
di `questions`. Insert dan increment dilakukan dalam satu transaksi; increment hanya jika insert benar-benar menambah baris.

**Alternatif.** `COUNT(*)` tiap baca (benar tapi lambat saat banyak suara); hanya counter tanpa tabel (satu user bisa vote berkali-kali).

**Bug umum.** Race: cek-lalu-insert tanpa constraint; counter tidak sinkron dengan tabel; double-tap menambah dua kali.

**Q&A**
1. *Bagaimana upvote dibuat idempoten?* — `INSERT ... ON CONFLICT DO NOTHING`; hanya kalau `RowsAffected == 1` counter ditambah. Tes mengirim
   10 request paralel dari user yang sama dan hasilnya tepat 1 suara.
2. *Kenapa constraint di database, bukan hanya di kode?* — Kode aplikasi bisa kalah race; constraint adalah satu-satunya penjaga yang benar
   saat ada banyak instance.
3. *Denormalisasi counter: untung-ruginya?* — Baca cepat dan bisa diurutkan dengan index, tapi harus dijaga konsistensinya (satu transaksi).
   Kalau drift, bisa direkonsiliasi dengan `UPDATE ... SET upvotes = (SELECT count(*) ...)`.
4. *Kenapa `upvoted` dihitung per viewer?* — Satu query `IN (...)` untuk semua id di halaman, bukan N+1.
5. *Siapa boleh menjawab?* — Hanya admin (`RequireRole("admin")`); role datang dari JWT yang ditandatangani server, bukan dari body.

---

## 5. Attendance & geofence (`internal/attendance`)

**Keputusan.** Urutan validasi dari yang termurah: QR → lokasi → jarak (haversine) → tulis DB. `UNIQUE(user_id, slot_id)` dan retry
mencegah double-book. Penolakan bisnis dikembalikan `200 + success:false + code`.

**Alternatif.** Mengembalikan 4xx untuk penolakan (valid, tetapi app harus membedakan "ditolak" dari "error jaringan"); PostGIS
(`ST_DWithin`, berguna untuk banyak venue); QR bertanda tangan dan berputar (lebih aman, lebih rumit).

**Bug umum.** Lintang/bujur tertukar; koordinat di luar rentang; `float` dibandingkan tanpa toleransi; geofence hanya di client;
double submit memakan dua slot.

**Q&A**
1. *Bagaimana geofence dihitung?* — Rumus haversine (jarak great-circle) antara posisi user dan venue, dibandingkan dengan radius.
   Akurat untuk ratusan meter; tidak perlu PostGIS untuk satu venue.
2. *Apakah geofence aman dari spoofing?* — Tidak sepenuhnya: lokasi dilaporkan client dan bisa dipalsukan. Ini kontrol lunak.
   Penguatan: QR yang berputar per sesi, validasi perangkat, atau pengecekan oleh panitia.
3. *Bagaimana mencegah double check-in saat double-tap?* — `UNIQUE(user_id, slot_id)`. Dua transaksi bisa memilih slot yang sama, tapi hanya
   satu insert yang menang; yang kalah mengulang dan mengambil slot berikutnya. Tes: 6 scan paralel untuk 3 slot → tepat 3 sukses.
4. *Kenapa penolakan check-in tetap HTTP 200?* — Ditolak adalah hasil normal bisnis, bukan kegagalan request; app cukup `switch` pada `code`.
   Trade-off: client harus memeriksa `success`. Itu keputusan yang bisa dipertahankan; jelaskan alasannya.
5. *Kenapa error `OutsideGeofenceError` berupa typed error?* — Membawa data (jarak, radius). Sentinel (`ErrInvalidQR`) cukup untuk yang tanpa data.
   Cek dengan `errors.Is` / `errors.As`.
6. *Kenapa QR dibandingkan sebelum menyentuh DB?* — Menolak request tak valid sedini mungkin menghemat query dan mengurangi permukaan serangan.

---

## 6. Notification & device (`internal/notification`)

**Keputusan.** Notifikasi bersifat broadcast; status baca per user di `notification_reads`. Pengiriman push di balik interface `Pusher`
(sekarang `LogPusher`). Token device di-upsert berdasarkan token.

**Alternatif.** Satu baris notifikasi per user (fan-out saat tulis: baca cepat, tulis mahal); mengirim push di dalam transaksi
(push bisa lambat dan tidak bisa di-rollback).

**Bug umum.** Token milik akun lama masih menerima push setelah ganti akun; push dikirim ke user yang mematikan notifikasi;
kegagalan push menggagalkan seluruh request.

**Q&A**
1. *Kenapa `Pusher` berupa interface?* — Dependency inversion: service tidak tahu FCM. Mengganti ke FCM = satu implementasi baru, tes tidak
   memerlukan jaringan.
2. *Kenapa device di-upsert, dan siapa pemilik token?* — Token adalah identitas install aplikasi; yang mendaftar terakhir menjadi pemiliknya
   (`ON CONFLICT (token) DO UPDATE SET user_id`). Menghapus device mensyaratkan token milik user itu (tes: user lain mendapat 404).
3. *Bagaimana status baca per user disimpan?* — Tabel `notification_reads (notification_id, user_id)`; `LEFT JOIN` menandai `unread`.
   `MarkRead` idempoten.
4. *Apa yang terjadi bila push gagal?* — Notifikasi tetap tersimpan; kegagalan hanya dicatat. Pengiriman idealnya lewat antrean
   (retry/backoff), belum diterapkan.
5. *Bagaimana setting `pushNotifications` dihormati?* — Query token melakukan `JOIN user_settings` dan hanya mengambil user yang mengaktifkannya.
