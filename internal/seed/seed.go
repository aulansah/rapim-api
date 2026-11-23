// Package seed fills an empty database with demo data. It is idempotent: it
// does nothing when users already exist.
package seed

import (
	"context"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/aulansah/rapim-api/internal/attendance"
	"github.com/aulansah/rapim-api/internal/event"
	"github.com/aulansah/rapim-api/internal/notification"
	"github.com/aulansah/rapim-api/internal/qa"
	"github.com/aulansah/rapim-api/internal/user"
)

const DemoPassword = "rapim12345"

func Run(ctx context.Context, db *gorm.DB) error {
	var n int64
	if err := db.WithContext(ctx).Model(&user.User{}).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(DemoPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		users := []*user.User{
			{Name: "Auldy Ansya Rullah", Email: "auldy@rapim.test", PasswordHash: string(hash), Role: user.RoleAttendee,
				JobTitle: "Middleware Integration Developer", Company: "PT Code Development ID"},
			{Name: "Admin RAPIM", Email: "admin@rapim.test", PasswordHash: string(hash), Role: user.RoleAdmin,
				JobTitle: "Event Admin", Company: "TelkomGroup"},
		}
		for _, u := range users {
			if err := tx.Create(u).Error; err != nil {
				return err
			}
			if err := tx.Create(&user.Settings{UserID: u.ID, PushNotifications: true, RundownReminder: true, Language: "Indonesia"}).Error; err != nil {
				return err
			}
		}

		wib := time.FixedZone("WIB", 7*3600)
		ts := func(s string) time.Time { t, _ := time.ParseInLocation("2006-01-02 15:04", s, wib); return t }

		for _, x := range []event.News{
			{Tag: "RAPIM 2024", Title: "Pembukaan RAPIM II TelkomGroup 2024 Resmi Dimulai", PublishedAt: ts("2024-11-02 08:00")},
			{Tag: "Update", Title: "Perubahan Ruangan Sesi Panel Diskusi Hari Ke-2", PublishedAt: ts("2024-11-02 09:30")},
			{Tag: "Pengumuman", Title: "Jangan Lupa Isi Transformation Insight Survey", PublishedAt: ts("2024-11-02 10:15")},
			{Tag: "RAPIM 2024", Title: "Dokumentasi Foto Hari Pertama Sudah Tersedia di Gallery", PublishedAt: ts("2024-11-01 20:00")},
		} {
			x := x
			if err := tx.Create(&x).Error; err != nil {
				return err
			}
		}

		type sess struct{ t, title, loc string }
		days := []struct {
			label, date string
			sessions    []sess
		}{
			{"Day 1 · 1 Nov", "2024-11-01", []sess{
				{"08.00", "Registrasi & Presensi Peserta", "Lobby Auditorium, Telkom Landmark Tower"},
				{"09.00", "Pembukaan & Sambutan Direksi", "Main Auditorium"},
				{"10.30", "Paparan Kinerja & Strategi 2025", "Main Auditorium"},
				{"12.00", "Istirahat, Sholat, Makan Siang", "Area Pre-function"},
				{"13.30", "Panel Diskusi: Transformasi Digital", "Main Auditorium"},
				{"16.00", "Penutupan Hari Pertama", "Main Auditorium"},
			}},
			{"Day 2 · 2 Nov", "2024-11-02", []sess{
				{"08.30", "Recap Hari Pertama", "Main Auditorium"},
				{"09.30", "Workshop Paralel", "Breakout Room 1–3"},
			}},
			{"Day 3 · 3 Nov", "2024-11-03", []sess{
				{"09.00", "Sesi Kesimpulan & Rencana Tindak Lanjut", "Main Auditorium"},
				{"11.00", "Penutupan Acara", "Main Auditorium"},
			}},
		}
		for _, d := range days {
			date, _ := time.Parse("2006-01-02", d.date)
			day := event.RundownDay{Label: d.label, DayDate: date}
			if err := tx.Omit("Sessions").Create(&day).Error; err != nil {
				return err
			}
			for _, s := range d.sessions {
				if err := tx.Create(&event.RundownSession{DayID: day.ID, StartsAt: s.t, Title: s.title, Location: s.loc}).Error; err != nil {
					return err
				}
			}
		}

		for i, d := range []string{"Day 1", "Day 1", "Day 1", "Day 2", "Day 2", "Day 2", "Day 1", "Day 2", "Day 1"} {
			g := event.GalleryItem{Day: d, ImageURL: "https://example.com/gallery/photo-" + string(rune('1'+i)) + ".jpg"}
			if err := tx.Create(&g).Error; err != nil {
				return err
			}
		}
		for _, f := range []event.FeedbackForm{
			{Title: "Transformation Insight Survey", URL: "https://bit.ly/RAPIM-TransformationInsightSurvey",
				Description: "1. Terdapat 5 pertanyaan.\n2. Mohon menjawab sesuai urutan nomor, mulai dari nomor 1, kemudian lanjut ke nomor 2, dan seterusnya.\n3. Terkait wordcloud, Anda hanya dapat mengisi 3 kata dan memiliki maksimal 3 kali kesempatan untuk memberikan jawaban."},
			{Title: "Feedback RAPIM II TelkomGroup 2024", Description: "Feedback Peserta RAPIM", URL: "https://example.com/feedback-form"},
		} {
			f := f
			if err := tx.Create(&f).Error; err != nil {
				return err
			}
		}
		for _, c := range []event.ContentFile{
			{Name: "Materi Paparan Direksi.pdf", Meta: "4.2 MB · PDF", FileURL: "https://example.com/files/materi-direksi.pdf", SizeKB: 4300},
			{Name: "Strategi Transformasi 2025.pptx", Meta: "8.7 MB · PPTX", FileURL: "https://example.com/files/strategi-2025.pptx", SizeKB: 8900},
			{Name: "Notulensi Rapat Panel.docx", Meta: "1.1 MB · DOCX", FileURL: "https://example.com/files/notulensi-panel.docx", SizeKB: 1100},
		} {
			c := c
			if err := tx.Create(&c).Error; err != nil {
				return err
			}
		}
		for i, name := range []string{"No Frame", "RAPIM 2024", "AKHLAK"} {
			if err := tx.Create(&event.SelfieFrame{Name: name, SortOrder: i}).Error; err != nil {
				return err
			}
		}

		answered := ts("2024-11-01 14:00")
		for _, q := range []qa.Question{
			{Kind: qa.KindAskBoe, Question: "Bagaimana roadmap transformasi digital TelkomGroup di 2025?", Answer: "Roadmap dipaparkan pada sesi strategi.", AnsweredBy: "Direktur Utama", AnsweredAt: &answered, Upvotes: 128},
			{Kind: qa.KindAskBoe, Question: "Apa fokus utama investasi infrastruktur tahun depan?", Answer: "Fokus pada konektivitas dan pusat data.", AnsweredBy: "Direktur Teknologi", AnsweredAt: &answered, Upvotes: 94},
			{Kind: qa.KindHelp, Question: "Bagaimana cara submit presensi?", Answer: "Buka tab Presence lalu tekan tombol Scan QR Code di lokasi acara."},
			{Kind: qa.KindHelp, Question: "QR code tidak bisa dipindai, harus bagaimana?", Answer: "Pastikan kamera memiliki izin akses, lalu coba di pencahayaan yang lebih terang."},
		} {
			q := q
			if err := tx.Create(&q).Error; err != nil {
				return err
			}
		}

		for i, a := range []struct{ title, sub string }{
			{"Day 1 — Pembukaan", "1 November 2024"},
			{"Day 2 — Workshop Paralel", "2 November 2024"},
			{"Day 3 — Penutupan", "3 November 2024"},
		} {
			if err := tx.Create(&attendance.Slot{Title: a.title, Subtitle: a.sub, SortOrder: i}).Error; err != nil {
				return err
			}
		}

		now := time.Now().UTC()
		for _, nf := range []notification.Notification{
			{Title: "Sesi Panel Diskusi dimulai 10 menit lagi", Link: "rapim://app/rundown", SentAt: now},
			{Title: "Jangan lupa isi Transformation Insight Survey", Link: "rapim://app/feedback", SentAt: now.Add(-time.Hour)},
			{Title: "Presensi Day 1 berhasil dicatat", Link: "rapim://app/attendance", SentAt: now.Add(-24 * time.Hour)},
		} {
			nf := nf
			if err := tx.Create(&nf).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
