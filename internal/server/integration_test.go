package server_test

// Integration tests run the real app against a real PostgreSQL (and Redis when
// TEST_REDIS_URL is set). They are skipped unless TEST_DATABASE_URL is set:
//
//	TEST_DATABASE_URL=postgres://rapim:rapim@localhost:5432/rapim_test?sslmode=disable go test ./...

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/aulansah/rapim-api/internal/config"
	"github.com/aulansah/rapim-api/internal/platform/cache"
	"github.com/aulansah/rapim-api/internal/platform/database"
	"github.com/aulansah/rapim-api/internal/seed"
	"github.com/aulansah/rapim-api/internal/server"
	"github.com/aulansah/rapim-api/migrations"
)

type env struct {
	t   *testing.T
	app *fiber.App
	db  *gorm.DB
}

type resp struct {
	Status int
	Body   []byte
}

func (r resp) JSON(t *testing.T, v any) {
	t.Helper()
	require.NoError(t, json.Unmarshal(r.Body, v), string(r.Body))
}

func (r resp) Map(t *testing.T) map[string]any {
	var m map[string]any
	r.JSON(t, &m)
	return m
}

func (r resp) List(t *testing.T) []map[string]any {
	var m []map[string]any
	r.JSON(t, &m)
	return m
}

func setup(t *testing.T, mutate func(*config.Config)) *env {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := database.Open(dsn, false)
	require.NoError(t, err)
	// Fresh schema per test: slow-ish but fully isolated.
	require.NoError(t, db.Exec("DROP SCHEMA public CASCADE; CREATE SCHEMA public;").Error)
	require.NoError(t, database.Migrate(db, migrations.FS))
	require.NoError(t, seed.Run(context.Background(), db))

	cfg := config.Config{
		AppEnv: "test", JWTSecret: "integration-test-secret-0123456789abcdef", CORSOrigins: "*",
		AccessTTL: 15 * 60e9, RefreshTTL: 24 * 3600e9, GeofenceEnabled: true,
		Venue: config.Venue{Name: "Venue", Lat: -6.230515, Lng: 106.818002, RadiusMeters: 300},
	}
	if mutate != nil {
		mutate(&cfg)
	}
	var c cache.Cache = cache.Noop{}
	if url := os.Getenv("TEST_REDIS_URL"); url != "" {
		rc, err := cache.NewRedis(url)
		require.NoError(t, err)
		require.NoError(t, rc.DeletePrefix(context.Background(), "event:"))
		c = rc
	}
	app := server.New(server.Deps{Cfg: cfg, Log: zap.NewNop(), DB: db, Cache: c, AuthRatePerMinute: 1000})
	return &env{t: t, app: app, db: db}
}

func (e *env) do(method, path, token string, body any) resp {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := e.app.Test(req, -1)
	require.NoError(e.t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{Status: res.StatusCode, Body: b}
}

func (e *env) login(email string) (access, refresh, userID string) {
	e.t.Helper()
	r := e.do("POST", "/api/auth/login", "", map[string]any{"email": email, "password": seed.DemoPassword})
	require.Equal(e.t, 200, r.Status, string(r.Body))
	m := r.Map(e.t)
	return m["accessToken"].(string), m["refreshToken"].(string), m["user"].(map[string]any)["id"].(string)
}

func (e *env) register(email string) (token, id string) {
	e.t.Helper()
	r := e.do("POST", "/api/auth/register", "", map[string]any{"name": "Tester " + email, "email": email, "password": "password123"})
	require.Equal(e.t, 201, r.Status, string(r.Body))
	m := r.Map(e.t)
	return m["accessToken"].(string), m["user"].(map[string]any)["id"].(string)
}

func TestHealthDocsAndNotFound(t *testing.T) {
	e := setup(t, nil)
	require.Equal(t, 200, e.do("GET", "/api/health", "", nil).Status)
	d := e.do("GET", "/docs", "", nil)
	require.Equal(t, 200, d.Status)
	require.Contains(t, string(d.Body), "RAPIM")
	require.Equal(t, 302, e.do("GET", "/", "", nil).Status)

	// Everything under /api except health and auth is behind the token check,
	// so an anonymous probe learns nothing about which routes exist.
	require.Equal(t, 401, e.do("GET", "/api/nope", "", nil).Status)
	tok, _, _ := e.login("auldy@rapim.test")
	nf := e.do("GET", "/api/nope", tok, nil)
	require.Equal(t, 404, nf.Status)
	require.Equal(t, "not_found", nf.Map(t)["code"])
	require.Equal(t, 404, e.do("GET", "/elsewhere", "", nil).Status)
}

func TestAuthFlow(t *testing.T) {
	e := setup(t, nil)

	// Protected routes need a token.
	require.Equal(t, 401, e.do("GET", "/api/profile", "", nil).Status)
	require.Equal(t, 401, e.do("GET", "/api/profile", "garbage", nil).Status)

	// Validation: 422 with per-field details keyed by JSON name.
	bad := e.do("POST", "/api/auth/register", "", map[string]any{"name": "A", "email": "not-an-email", "password": "short"})
	require.Equal(t, 422, bad.Status)
	details := bad.Map(t)["details"].(map[string]any)
	require.Contains(t, details, "email")
	require.Contains(t, details, "password")
	require.Contains(t, details, "name")

	// Register -> 201, role is forced to attendee even if the client asks for admin.
	r := e.do("POST", "/api/auth/register", "", map[string]any{
		"name": "Budi Santoso", "email": "Budi@Example.com", "password": "password123", "role": "admin"})
	require.Equal(t, 201, r.Status, string(r.Body))
	u := r.Map(t)["user"].(map[string]any)
	require.Equal(t, "attendee", u["role"])
	require.Equal(t, "Budi", u["firstName"])
	token := r.Map(t)["accessToken"].(string)

	// Email is case-insensitive unique.
	dup := e.do("POST", "/api/auth/register", "", map[string]any{"name": "Budi 2", "email": "budi@example.com", "password": "password123"})
	require.Equal(t, 409, dup.Status)

	// Profile works with the token; password hash never leaks.
	p := e.do("GET", "/api/profile", token, nil)
	require.Equal(t, 200, p.Status)
	require.NotContains(t, string(p.Body), "assword")

	// Wrong password and unknown email look identical.
	w1 := e.do("POST", "/api/auth/login", "", map[string]any{"email": "budi@example.com", "password": "wrong-password"})
	w2 := e.do("POST", "/api/auth/login", "", map[string]any{"email": "ghost@example.com", "password": "wrong-password"})
	require.Equal(t, 401, w1.Status)
	require.Equal(t, w1.Body, w2.Body)

	// Profile update is partial.
	up := e.do("PATCH", "/api/profile", token, map[string]any{"company": "Telkom"})
	require.Equal(t, 200, up.Status)
	require.Equal(t, "Telkom", up.Map(t)["company"])
	require.Equal(t, "Budi Santoso", up.Map(t)["name"])
}

func TestRefreshRotationAndReuseDetection(t *testing.T) {
	e := setup(t, nil)
	_, refresh1, _ := e.login("auldy@rapim.test")

	r := e.do("POST", "/api/auth/refresh", "", map[string]any{"refreshToken": refresh1})
	require.Equal(t, 200, r.Status, string(r.Body))
	refresh2 := r.Map(t)["refreshToken"].(string)
	require.NotEqual(t, refresh1, refresh2)

	// Replaying the consumed token fails AND revokes the whole token family.
	require.Equal(t, 401, e.do("POST", "/api/auth/refresh", "", map[string]any{"refreshToken": refresh1}).Status)
	require.Equal(t, 401, e.do("POST", "/api/auth/refresh", "", map[string]any{"refreshToken": refresh2}).Status)

	// Logout revokes a token.
	_, refresh3, _ := e.login("auldy@rapim.test")
	require.Equal(t, 204, e.do("POST", "/api/auth/logout", "", map[string]any{"refreshToken": refresh3}).Status)
	require.Equal(t, 401, e.do("POST", "/api/auth/refresh", "", map[string]any{"refreshToken": refresh3}).Status)
}

func TestConcurrentRefreshOnlyOneWins(t *testing.T) {
	e := setup(t, nil)
	_, refresh, _ := e.login("auldy@rapim.test")
	var wg sync.WaitGroup
	statuses := make([]int, 6)
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i] = e.do("POST", "/api/auth/refresh", "", map[string]any{"refreshToken": refresh}).Status
		}()
	}
	wg.Wait()
	ok := 0
	for _, s := range statuses {
		if s == 200 {
			ok++
		}
	}
	require.Equal(t, 1, ok, "statuses: %v", statuses)
}

func TestEventContentAndAdminRBAC(t *testing.T) {
	e := setup(t, nil)
	user, _, _ := e.login("auldy@rapim.test")
	admin, _, _ := e.login("admin@rapim.test")

	news := e.do("GET", "/api/news", user, nil).List(t)
	require.Len(t, news, 4)
	require.Equal(t, "Jangan Lupa Isi Transformation Insight Survey", news[0]["title"]) // newest first (10:15)

	rd := e.do("GET", "/api/rundown", user, nil).List(t)
	require.Len(t, rd, 3)
	require.Len(t, rd[0]["sessions"], 6)
	first := rd[0]["sessions"].([]any)[0].(map[string]any)
	require.Equal(t, "08.00", first["time"])

	require.Len(t, e.do("GET", "/api/gallery?day=day%202", user, nil).List(t), 4)
	require.Len(t, e.do("GET", "/api/feedback", user, nil).List(t), 2)
	require.Len(t, e.do("GET", "/api/content", user, nil).List(t), 3)
	require.Len(t, e.do("GET", "/api/akhlak", user, nil).List(t), 6)
	require.Len(t, e.do("GET", "/api/help", user, nil).List(t), 2)
	var frames []string
	e.do("GET", "/api/selfie/frames", user, nil).JSON(t, &frames)
	require.Equal(t, []string{"No Frame", "RAPIM 2024", "AKHLAK"}, frames)

	// Attendee cannot write; admin can.
	body := map[string]any{"tag": "Update", "title": "Berita dari admin", "body": "isi"}
	require.Equal(t, 403, e.do("POST", "/api/news", user, body).Status)
	require.Equal(t, 422, e.do("POST", "/api/news", admin, map[string]any{"tag": "x"}).Status)
	created := e.do("POST", "/api/news", admin, body)
	require.Equal(t, 201, created.Status, string(created.Body))
	id := created.Map(t)["id"].(string)
	require.Len(t, e.do("GET", "/api/news", user, nil).List(t), 5)

	// Update, then soft delete: gone from the API, still present in the table.
	require.Equal(t, 200, e.do("PUT", "/api/news/"+id, admin, map[string]any{"tag": "Update", "title": "Judul baru", "body": ""}).Status)
	require.Equal(t, "Judul baru", e.do("GET", "/api/news/"+id, user, nil).Map(t)["title"])
	require.Equal(t, 204, e.do("DELETE", "/api/news/"+id, admin, nil).Status)
	require.Equal(t, 404, e.do("GET", "/api/news/"+id, user, nil).Status)
	require.Equal(t, 404, e.do("DELETE", "/api/news/"+id, admin, nil).Status)
	var rows int64
	e.db.Raw("SELECT count(*) FROM news WHERE id = ? AND deleted_at IS NOT NULL", id).Scan(&rows)
	require.EqualValues(t, 1, rows)

	// Malformed id is a clean 404, not a 500.
	require.Equal(t, 404, e.do("GET", "/api/news/not-a-uuid", user, nil).Status)

	// Admin adds a day + session; rundown reflects it.
	day := e.do("POST", "/api/rundown/days", admin, map[string]any{"label": "Day 4", "date": "2024-11-04"})
	require.Equal(t, 201, day.Status, string(day.Body))
	did := day.Map(t)["id"].(string)
	require.Equal(t, 422, e.do("POST", "/api/rundown/days", admin, map[string]any{"label": "Day 5", "date": "04-11-2024"}).Status)
	ss := e.do("POST", "/api/rundown/days/"+did+"/sessions", admin, map[string]any{"time": "09.00", "title": "Sesi baru", "location": "R1"})
	require.Equal(t, 201, ss.Status, string(ss.Body))
	require.Equal(t, 404, e.do("POST", "/api/rundown/days/00000000-0000-0000-0000-000000000000/sessions", admin, map[string]any{"time": "09.00", "title": "x"}).Status)
	require.Len(t, e.do("GET", "/api/rundown", user, nil).List(t), 4)
	require.Equal(t, 204, e.do("DELETE", "/api/rundown/sessions/"+ss.Map(t)["id"].(string), admin, nil).Status)
}

func TestRedisCacheInvalidation(t *testing.T) {
	if os.Getenv("TEST_REDIS_URL") == "" {
		t.Skip("TEST_REDIS_URL not set")
	}
	e := setup(t, nil)
	user, _, _ := e.login("auldy@rapim.test")
	admin, _, _ := e.login("admin@rapim.test")

	require.Len(t, e.do("GET", "/api/news", user, nil).List(t), 4) // fills the cache

	// A write that bypasses the app is invisible while the cache is warm...
	require.NoError(t, e.db.Exec(`INSERT INTO news (tag, title) VALUES ('x','direct insert')`).Error)
	require.Len(t, e.do("GET", "/api/news", user, nil).List(t), 4, "served from cache")

	// ...but a write through the API invalidates it, so the next read is fresh.
	require.Equal(t, 201, e.do("POST", "/api/news", admin, map[string]any{"tag": "t", "title": "via api"}).Status)
	require.Len(t, e.do("GET", "/api/news", user, nil).List(t), 6)
}

func TestAskBoeAndUpvotes(t *testing.T) {
	e := setup(t, nil)
	u1, _, _ := e.login("auldy@rapim.test")
	u2, _ := e.register("second@example.com")
	admin, _, _ := e.login("admin@rapim.test")

	list := e.do("GET", "/api/askboe", u1, nil).List(t)
	require.Len(t, list, 2)
	require.Equal(t, float64(128), list[0]["upvotes"]) // most upvoted first
	require.Equal(t, true, list[0]["answered"])
	require.Equal(t, "Dijawab oleh Direktur Utama", list[0]["meta"])

	require.Equal(t, 422, e.do("POST", "/api/askboe", u1, map[string]any{"question": "  "}).Status)
	q := e.do("POST", "/api/askboe", u1, map[string]any{"question": "Kapan hasil RAPIM dibagikan?"})
	require.Equal(t, 201, q.Status, string(q.Body))
	qid := q.Map(t)["id"].(string)
	require.Equal(t, "Menunggu jawaban dari BoE", q.Map(t)["meta"])
	require.Equal(t, false, q.Map(t)["answered"])

	// Idempotent upvote: ten concurrent votes by the same user count once.
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); e.do("POST", "/api/askboe/"+qid+"/upvote", u1, nil) }()
	}
	wg.Wait()
	var votes int
	e.db.Raw("SELECT upvotes FROM questions WHERE id = ?", qid).Scan(&votes)
	require.Equal(t, 1, votes)

	require.Equal(t, 200, e.do("POST", "/api/askboe/"+qid+"/upvote", u2, nil).Status)
	e.db.Raw("SELECT upvotes FROM questions WHERE id = ?", qid).Scan(&votes)
	require.Equal(t, 2, votes)

	// `upvoted` is per viewer.
	for _, item := range e.do("GET", "/api/askboe", u1, nil).List(t) {
		if item["id"] == qid {
			require.Equal(t, true, item["upvoted"])
		}
	}
	require.Equal(t, 200, e.do("DELETE", "/api/askboe/"+qid+"/upvote", u2, nil).Status)
	require.Equal(t, 200, e.do("DELETE", "/api/askboe/"+qid+"/upvote", u2, nil).Status) // idempotent
	e.db.Raw("SELECT upvotes FROM questions WHERE id = ?", qid).Scan(&votes)
	require.Equal(t, 1, votes)

	require.Equal(t, 404, e.do("POST", "/api/askboe/00000000-0000-0000-0000-000000000000/upvote", u1, nil).Status)

	// Only admins answer.
	ans := map[string]any{"answer": "Minggu depan.", "answeredBy": "Direktur Utama"}
	require.Equal(t, 403, e.do("PUT", "/api/askboe/"+qid+"/answer", u1, ans).Status)
	a := e.do("PUT", "/api/askboe/"+qid+"/answer", admin, ans)
	require.Equal(t, 200, a.Status, string(a.Body))
	require.Equal(t, true, a.Map(t)["answered"])
}

func TestAttendanceCheckIn(t *testing.T) {
	e := setup(t, nil)
	tok, _, uid := e.login("auldy@rapim.test")

	p := e.do("GET", "/api/presence", tok, nil).Map(t)
	qr := p["qrValue"].(string)
	require.Equal(t, "RAPIM-ATTENDANCE:"+uid, qr)

	att := e.do("GET", "/api/attendance", tok, nil).List(t)
	require.Len(t, att, 3)
	for _, a := range att {
		require.Equal(t, "pending", a["status"])
	}

	inside := map[string]any{"qrValue": qr, "lat": -6.2306, "lng": 106.8181}
	outside := map[string]any{"qrValue": qr, "lat": -6.30, "lng": 106.90}

	r := e.do("POST", "/api/presence/checkin", tok, map[string]any{"qrValue": "wrong"})
	require.Equal(t, 200, r.Status) // rejections are HTTP 200 + success:false
	require.Equal(t, "invalid_qr", r.Map(t)["code"])
	require.Equal(t, false, r.Map(t)["success"])

	require.Equal(t, "location_required", e.do("POST", "/api/presence/checkin", tok, map[string]any{"qrValue": qr}).Map(t)["code"])

	o := e.do("POST", "/api/presence/checkin", tok, outside).Map(t)
	require.Equal(t, "outside_geofence", o["code"])
	require.Greater(t, o["distanceMeters"].(float64), float64(300))
	require.Equal(t, float64(300), o["radiusMeters"])

	ok := e.do("POST", "/api/presence/checkin", tok, inside).Map(t)
	require.Equal(t, true, ok["success"], ok)
	rec := ok["record"].(map[string]any)
	require.Equal(t, "present", rec["status"])
	require.Equal(t, "Day 1 — Pembukaan", rec["title"])

	// Someone else's QR does not work for me.
	tok2, _ := e.register("other@example.com")
	other := e.do("POST", "/api/presence/checkin", tok2, inside).Map(t)
	require.Equal(t, "invalid_qr", other["code"])

	// Fill the remaining slots, then nothing is pending.
	require.Equal(t, true, e.do("POST", "/api/presence/checkin", tok, inside).Map(t)["success"])
	require.Equal(t, true, e.do("POST", "/api/presence/checkin", tok, inside).Map(t)["success"])
	require.Equal(t, "nothing_pending", e.do("POST", "/api/presence/checkin", tok, inside).Map(t)["code"])

	for _, a := range e.do("GET", "/api/attendance", tok, nil).List(t) {
		require.Equal(t, "present", a["status"])
	}

	// Location + distance.
	require.Equal(t, float64(300), e.do("GET", "/api/location", tok, nil).Map(t)["radiusMeters"])
	d := e.do("GET", "/api/location/distance?lat=-6.2305&lng=106.8180", tok, nil).Map(t)
	require.Equal(t, true, d["inside"])
	require.Equal(t, 400, e.do("GET", "/api/location/distance?lat=abc&lng=1", tok, nil).Status)
	require.Equal(t, 400, e.do("GET", "/api/location/distance?lat=100&lng=1", tok, nil).Status)
}

func TestConcurrentCheckInsNeverDoubleBook(t *testing.T) {
	e := setup(t, nil)
	tok, _, uid := e.login("auldy@rapim.test")
	body := map[string]any{"qrValue": "RAPIM-ATTENDANCE:" + uid, "lat": -6.2306, "lng": 106.8181}

	var wg sync.WaitGroup
	results := make([]string, 6)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], _ = e.do("POST", "/api/presence/checkin", tok, body).Map(t)["code"].(string)
		}()
	}
	wg.Wait()

	okCount := 0
	for _, c := range results {
		if c == "ok" {
			okCount++
		}
	}
	// 3 slots, 6 simultaneous scans: exactly 3 succeed, the rest get nothing_pending.
	require.Equal(t, 3, okCount, "results: %v", results)
	var n int64
	e.db.Raw("SELECT count(DISTINCT slot_id) FROM attendance_records WHERE user_id = ?", uid).Scan(&n)
	require.EqualValues(t, 3, n)
}

func TestGeofenceDisabled(t *testing.T) {
	e := setup(t, func(c *config.Config) { c.GeofenceEnabled = false })
	tok, _, uid := e.login("auldy@rapim.test")
	r := e.do("POST", "/api/presence/checkin", tok, map[string]any{"qrValue": "RAPIM-ATTENDANCE:" + uid}).Map(t)
	require.Equal(t, true, r["success"])
}

func TestNotificationsDevicesAndSettings(t *testing.T) {
	e := setup(t, nil)
	u1, _, _ := e.login("auldy@rapim.test")
	u2, _ := e.register("n2@example.com")
	admin, _, _ := e.login("admin@rapim.test")

	list := e.do("GET", "/api/notifications", u1, nil).List(t)
	require.Len(t, list, 3)
	require.Equal(t, "Sesi Panel Diskusi dimulai 10 menit lagi", list[0]["title"])
	require.Equal(t, "rapim://app/rundown", list[0]["link"])
	for _, n := range list {
		require.Equal(t, true, n["unread"])
	}

	// Read state is per user and idempotent.
	id := list[0]["id"].(string)
	for i := 0; i < 2; i++ {
		r := e.do("PATCH", "/api/notifications/"+id+"/read", u1, nil)
		require.Equal(t, 200, r.Status, string(r.Body))
		require.Equal(t, false, r.Map(t)["unread"])
	}
	require.Equal(t, false, e.do("GET", "/api/notifications", u1, nil).List(t)[0]["unread"])
	require.Equal(t, true, e.do("GET", "/api/notifications", u2, nil).List(t)[0]["unread"])
	require.Equal(t, 404, e.do("PATCH", "/api/notifications/00000000-0000-0000-0000-000000000000/read", u1, nil).Status)

	// Only admin publishes.
	n := map[string]any{"title": "Sesi dimulai 10 menit lagi", "link": "rapim://app/rundown"}
	require.Equal(t, 403, e.do("POST", "/api/notifications", u1, n).Status)
	require.Equal(t, 201, e.do("POST", "/api/notifications", admin, n).Status)
	require.Len(t, e.do("GET", "/api/notifications", u2, nil).List(t), 4)

	// Devices: validation, upsert by token, ownership on delete.
	require.Equal(t, 422, e.do("POST", "/api/devices", u1, map[string]any{"token": "t1", "platform": "windows"}).Status)
	require.Equal(t, 201, e.do("POST", "/api/devices", u1, map[string]any{"token": "t1", "platform": "android"}).Status)
	require.Equal(t, 201, e.do("POST", "/api/devices", u1, map[string]any{"token": "t1", "platform": "ios"}).Status)
	var cnt int64
	e.db.Raw("SELECT count(*) FROM devices WHERE token = 't1'").Scan(&cnt)
	require.EqualValues(t, 1, cnt)
	require.Equal(t, 404, e.do("DELETE", "/api/devices/t1", u2, nil).Status, "cannot delete someone else's device")
	require.Equal(t, 204, e.do("DELETE", "/api/devices/t1", u1, nil).Status)
	require.Equal(t, 404, e.do("DELETE", "/api/devices/t1", u1, nil).Status)

	// Settings are per user.
	s := e.do("GET", "/api/settings", u1, nil).Map(t)
	require.Equal(t, true, s["pushNotifications"])
	require.Equal(t, "1.0.0", s["appVersion"])
	put := e.do("PUT", "/api/settings", u1, map[string]any{"pushNotifications": false, "darkMode": true, "rundownReminder": true, "language": "English"})
	require.Equal(t, 200, put.Status, string(put.Body))
	require.Equal(t, true, e.do("GET", "/api/settings", u1, nil).Map(t)["darkMode"])
	require.Equal(t, false, e.do("GET", "/api/settings", u2, nil).Map(t)["darkMode"])
	require.Equal(t, 422, e.do("PUT", "/api/settings", u1, map[string]any{"pushNotifications": true}).Status) // language required
}

// Behind a proxy every request arrives from the proxy's address. With
// PROXY_HEADER set, the login rate limit is counted per real client instead of
// one shared bucket for everybody.
func TestRateLimitPerClientBehindProxy(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	e := setup(t, func(c *config.Config) { c.ProxyHeader = "X-Forwarded-For" })
	app := server.New(server.Deps{Cfg: config.Config{JWTSecret: "x-secret-x-secret-x-secret-x-secret", CORSOrigins: "*",
		AccessTTL: 15 * 60e9, RefreshTTL: 3600e9, ProxyHeader: "X-Forwarded-For"}, Log: zap.NewNop(), DB: e.db, Cache: cache.Noop{}, AuthRatePerMinute: 2})
	login := func(ip string) int {
		req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader([]byte(`{"email":"x@example.com","password":"wrong-password"}`)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", ip)
		res, err := app.Test(req, -1)
		require.NoError(t, err)
		return res.StatusCode
	}
	require.Equal(t, 401, login("203.0.113.10"))
	require.Equal(t, 401, login("203.0.113.10"))
	require.Equal(t, 429, login("203.0.113.10"), "third attempt from the same client is limited")
	require.Equal(t, 401, login("198.51.100.7"), "another client has its own bucket")
}

func TestMethodsAndBody(t *testing.T) {
	e := setup(t, nil)
	tok, _, _ := e.login("auldy@rapim.test")
	req := httptest.NewRequest("POST", "/api/askboe", bytes.NewReader([]byte("{not json")))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := e.app.Test(req, -1)
	require.NoError(t, err)
	require.Equal(t, http.StatusBadRequest, res.StatusCode)
}
