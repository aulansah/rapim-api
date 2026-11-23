// Package event serves the read-mostly event content: news, rundown, gallery,
// feedback forms, downloadable content and selfie frames. Reads are cached in
// Redis; admin writes invalidate the cache.
package event

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/aulansah/rapim-api/internal/platform/cache"
	"github.com/aulansah/rapim-api/internal/platform/dbx"
)

var ErrNotFound = errors.New("not found")

// ---- GORM models ----

type News struct {
	dbx.Base
	Tag         string
	Title       string
	Body        string
	PublishedAt time.Time
}

type RundownDay struct {
	dbx.Base
	Label    string
	DayDate  time.Time        `gorm:"type:date"`
	Sessions []RundownSession `gorm:"foreignKey:DayID"`
}

type RundownSession struct {
	dbx.Base
	DayID    uuid.UUID `gorm:"type:uuid"`
	StartsAt string
	Title    string
	Location string
}

type GalleryItem struct {
	dbx.Base
	Day      string
	ImageURL string
	Caption  string
}

type FeedbackForm struct {
	dbx.Base
	Title       string
	Description string
	URL         string
}

type ContentFile struct {
	dbx.Base
	Name    string
	Meta    string
	FileURL string
	SizeKB  int
}

type SelfieFrame struct {
	dbx.Base
	Name      string
	SortOrder int
}

// ---- API shapes ----

type NewsDTO struct {
	ID        string    `json:"id"`
	Tag       string    `json:"tag"`
	Title     string    `json:"title"`
	Body      string    `json:"body,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

type SessionDTO struct {
	ID       string `json:"id"`
	Time     string `json:"time"`
	Title    string `json:"title"`
	Location string `json:"location"`
}

type DayDTO struct {
	ID       string       `json:"id"`
	Label    string       `json:"label"`
	Date     string       `json:"date"`
	Sessions []SessionDTO `json:"sessions"`
}

type GalleryDTO struct {
	ID       string `json:"id"`
	Day      string `json:"day"`
	ImageURL string `json:"imageUrl"`
	Caption  string `json:"caption,omitempty"`
}

type FeedbackDTO struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	URL         string `json:"url"`
}

type ContentDTO struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Meta    string `json:"meta"`
	FileURL string `json:"fileUrl"`
	SizeKB  int    `json:"sizeKb"`
}

type AkhlakDTO struct {
	Key         string `json:"key"`
	Description string `json:"description"`
}

// ---- inputs (admin) ----

type NewsInput struct {
	Tag   string `json:"tag" validate:"required,max=40"`
	Title string `json:"title" validate:"required,min=3,max=200"`
	Body  string `json:"body" validate:"max=5000"`
}

type DayInput struct {
	Label string `json:"label" validate:"required,max=60"`
	Date  string `json:"date" validate:"required,datetime=2006-01-02"`
}

type SessionInput struct {
	Time     string `json:"time" validate:"required,max=10"`
	Title    string `json:"title" validate:"required,max=200"`
	Location string `json:"location" validate:"max=200"`
}

type GalleryInput struct {
	Day      string `json:"day" validate:"required,max=20"`
	ImageURL string `json:"imageUrl" validate:"required,url"`
	Caption  string `json:"caption" validate:"max=200"`
}

// ---- repository ----

type Repository interface {
	ListNews(ctx context.Context) ([]News, error)
	GetNews(ctx context.Context, id uuid.UUID) (*News, error)
	CreateNews(ctx context.Context, n *News) error
	UpdateNews(ctx context.Context, n *News) error
	DeleteNews(ctx context.Context, id uuid.UUID) error

	ListRundown(ctx context.Context) ([]RundownDay, error)
	CreateDay(ctx context.Context, d *RundownDay) error
	CreateSession(ctx context.Context, s *RundownSession) error
	DeleteSession(ctx context.Context, id uuid.UUID) error

	ListGallery(ctx context.Context, day string) ([]GalleryItem, error)
	CreateGallery(ctx context.Context, g *GalleryItem) error

	ListFeedback(ctx context.Context) ([]FeedbackForm, error)
	ListContent(ctx context.Context) ([]ContentFile, error)
	ListSelfieFrames(ctx context.Context) ([]SelfieFrame, error)
}

type gormRepo struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) Repository { return &gormRepo{db: db} }

func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

func (r *gormRepo) ListNews(ctx context.Context) ([]News, error) {
	var out []News
	return out, r.db.WithContext(ctx).Order("published_at DESC").Find(&out).Error
}

func (r *gormRepo) GetNews(ctx context.Context, id uuid.UUID) (*News, error) {
	var n News
	if err := r.db.WithContext(ctx).First(&n, "id = ?", id).Error; err != nil {
		return nil, notFound(err)
	}
	return &n, nil
}

func (r *gormRepo) CreateNews(ctx context.Context, n *News) error {
	return r.db.WithContext(ctx).Create(n).Error
}

func (r *gormRepo) UpdateNews(ctx context.Context, n *News) error {
	return r.db.WithContext(ctx).Save(n).Error
}

// DeleteNews is a soft delete: GORM sets deleted_at because of gorm.DeletedAt.
func (r *gormRepo) DeleteNews(ctx context.Context, id uuid.UUID) error {
	res := r.db.WithContext(ctx).Delete(&News{}, "id = ?", id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepo) ListRundown(ctx context.Context) ([]RundownDay, error) {
	var out []RundownDay
	err := r.db.WithContext(ctx).
		Preload("Sessions", func(db *gorm.DB) *gorm.DB { return db.Order("starts_at ASC") }).
		Order("day_date ASC").Find(&out).Error
	return out, err
}

func (r *gormRepo) CreateDay(ctx context.Context, d *RundownDay) error {
	return r.db.WithContext(ctx).Omit("Sessions").Create(d).Error
}

func (r *gormRepo) CreateSession(ctx context.Context, s *RundownSession) error {
	var n int64
	if err := r.db.WithContext(ctx).Model(&RundownDay{}).Where("id = ?", s.DayID).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return r.db.WithContext(ctx).Create(s).Error
}

func (r *gormRepo) DeleteSession(ctx context.Context, id uuid.UUID) error {
	res := r.db.WithContext(ctx).Delete(&RundownSession{}, "id = ?", id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepo) ListGallery(ctx context.Context, day string) ([]GalleryItem, error) {
	var out []GalleryItem
	q := r.db.WithContext(ctx).Order("created_at ASC")
	if day != "" {
		q = q.Where("lower(day) = lower(?)", day)
	}
	return out, q.Find(&out).Error
}

func (r *gormRepo) CreateGallery(ctx context.Context, g *GalleryItem) error {
	return r.db.WithContext(ctx).Create(g).Error
}

func (r *gormRepo) ListFeedback(ctx context.Context) ([]FeedbackForm, error) {
	var out []FeedbackForm
	return out, r.db.WithContext(ctx).Order("created_at ASC").Find(&out).Error
}

func (r *gormRepo) ListContent(ctx context.Context) ([]ContentFile, error) {
	var out []ContentFile
	return out, r.db.WithContext(ctx).Order("created_at ASC").Find(&out).Error
}

func (r *gormRepo) ListSelfieFrames(ctx context.Context) ([]SelfieFrame, error) {
	var out []SelfieFrame
	return out, r.db.WithContext(ctx).Order("sort_order ASC").Find(&out).Error
}

// ---- service ----

const (
	cachePrefix = "event:"
	cacheTTL    = 5 * time.Minute
)

type Service struct {
	repo  Repository
	cache cache.Cache
}

func NewService(repo Repository, c cache.Cache) *Service { return &Service{repo: repo, cache: c} }

func (s *Service) invalidate(ctx context.Context) { _ = s.cache.DeletePrefix(ctx, cachePrefix) }

func (s *Service) News(ctx context.Context) ([]NewsDTO, error) {
	return cache.Remember(ctx, s.cache, cachePrefix+"news", cacheTTL, func() ([]NewsDTO, error) {
		rows, err := s.repo.ListNews(ctx)
		out := make([]NewsDTO, 0, len(rows))
		for _, n := range rows {
			out = append(out, newsDTO(n))
		}
		return out, err
	})
}

func (s *Service) NewsByID(ctx context.Context, id uuid.UUID) (NewsDTO, error) {
	n, err := s.repo.GetNews(ctx, id)
	if err != nil {
		return NewsDTO{}, err
	}
	return newsDTO(*n), nil
}

func (s *Service) CreateNews(ctx context.Context, in NewsInput) (NewsDTO, error) {
	n := &News{Tag: in.Tag, Title: in.Title, Body: in.Body, PublishedAt: time.Now().UTC()}
	if err := s.repo.CreateNews(ctx, n); err != nil {
		return NewsDTO{}, err
	}
	s.invalidate(ctx)
	return newsDTO(*n), nil
}

func (s *Service) UpdateNews(ctx context.Context, id uuid.UUID, in NewsInput) (NewsDTO, error) {
	n, err := s.repo.GetNews(ctx, id)
	if err != nil {
		return NewsDTO{}, err
	}
	n.Tag, n.Title, n.Body = in.Tag, in.Title, in.Body
	if err := s.repo.UpdateNews(ctx, n); err != nil {
		return NewsDTO{}, err
	}
	s.invalidate(ctx)
	return newsDTO(*n), nil
}

func (s *Service) DeleteNews(ctx context.Context, id uuid.UUID) error {
	if err := s.repo.DeleteNews(ctx, id); err != nil {
		return err
	}
	s.invalidate(ctx)
	return nil
}

func (s *Service) Rundown(ctx context.Context) ([]DayDTO, error) {
	return cache.Remember(ctx, s.cache, cachePrefix+"rundown", cacheTTL, func() ([]DayDTO, error) {
		days, err := s.repo.ListRundown(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]DayDTO, 0, len(days))
		for _, d := range days {
			out = append(out, dayDTO(d))
		}
		return out, nil
	})
}

func (s *Service) CreateDay(ctx context.Context, in DayInput) (DayDTO, error) {
	date, err := time.Parse("2006-01-02", in.Date)
	if err != nil {
		return DayDTO{}, err
	}
	d := &RundownDay{Label: in.Label, DayDate: date}
	if err := s.repo.CreateDay(ctx, d); err != nil {
		return DayDTO{}, err
	}
	s.invalidate(ctx)
	return dayDTO(*d), nil
}

func (s *Service) CreateSession(ctx context.Context, dayID uuid.UUID, in SessionInput) (SessionDTO, error) {
	rs := &RundownSession{DayID: dayID, StartsAt: in.Time, Title: in.Title, Location: in.Location}
	if err := s.repo.CreateSession(ctx, rs); err != nil {
		return SessionDTO{}, err
	}
	s.invalidate(ctx)
	return sessionDTO(*rs), nil
}

func (s *Service) DeleteSession(ctx context.Context, id uuid.UUID) error {
	if err := s.repo.DeleteSession(ctx, id); err != nil {
		return err
	}
	s.invalidate(ctx)
	return nil
}

func (s *Service) Gallery(ctx context.Context, day string) ([]GalleryDTO, error) {
	return cache.Remember(ctx, s.cache, cachePrefix+"gallery:"+day, cacheTTL, func() ([]GalleryDTO, error) {
		rows, err := s.repo.ListGallery(ctx, day)
		out := make([]GalleryDTO, 0, len(rows))
		for _, g := range rows {
			out = append(out, GalleryDTO{ID: g.ID.String(), Day: g.Day, ImageURL: g.ImageURL, Caption: g.Caption})
		}
		return out, err
	})
}

func (s *Service) CreateGallery(ctx context.Context, in GalleryInput) (GalleryDTO, error) {
	g := &GalleryItem{Day: in.Day, ImageURL: in.ImageURL, Caption: in.Caption}
	if err := s.repo.CreateGallery(ctx, g); err != nil {
		return GalleryDTO{}, err
	}
	s.invalidate(ctx)
	return GalleryDTO{ID: g.ID.String(), Day: g.Day, ImageURL: g.ImageURL, Caption: g.Caption}, nil
}

func (s *Service) Feedback(ctx context.Context) ([]FeedbackDTO, error) {
	return cache.Remember(ctx, s.cache, cachePrefix+"feedback", cacheTTL, func() ([]FeedbackDTO, error) {
		rows, err := s.repo.ListFeedback(ctx)
		out := make([]FeedbackDTO, 0, len(rows))
		for _, f := range rows {
			out = append(out, FeedbackDTO{ID: f.ID.String(), Title: f.Title, Description: f.Description, URL: f.URL})
		}
		return out, err
	})
}

func (s *Service) Content(ctx context.Context) ([]ContentDTO, error) {
	return cache.Remember(ctx, s.cache, cachePrefix+"content", cacheTTL, func() ([]ContentDTO, error) {
		rows, err := s.repo.ListContent(ctx)
		out := make([]ContentDTO, 0, len(rows))
		for _, f := range rows {
			out = append(out, ContentDTO{ID: f.ID.String(), Name: f.Name, Meta: f.Meta, FileURL: f.FileURL, SizeKB: f.SizeKB})
		}
		return out, err
	})
}

func (s *Service) SelfieFrames(ctx context.Context) ([]string, error) {
	rows, err := s.repo.ListSelfieFrames(ctx)
	out := make([]string, 0, len(rows))
	for _, f := range rows {
		out = append(out, f.Name)
	}
	return out, err
}

// Akhlak is fixed company content, so it lives in code, not the database.
func (s *Service) Akhlak() []AkhlakDTO {
	return []AkhlakDTO{
		{"Amanah", "Memegang teguh kepercayaan yang diberikan"},
		{"Kompeten", "Terus belajar dan mengembangkan kapabilitas"},
		{"Harmonis", "Saling peduli dan menghargai perbedaan"},
		{"Loyal", "Berdedikasi dan mengutamakan kepentingan Bangsa dan Negara"},
		{"Adaptif", "Terus berinovasi dan antusias dalam menggerakkan ataupun menghadapi perubahan"},
		{"Kolaboratif", "Membangun kerja sama yang sinergis"},
	}
}

func newsDTO(n News) NewsDTO {
	return NewsDTO{ID: n.ID.String(), Tag: n.Tag, Title: n.Title, Body: n.Body, Timestamp: n.PublishedAt}
}

func sessionDTO(s RundownSession) SessionDTO {
	return SessionDTO{ID: s.ID.String(), Time: s.StartsAt, Title: s.Title, Location: s.Location}
}

func dayDTO(d RundownDay) DayDTO {
	out := DayDTO{ID: d.ID.String(), Label: d.Label, Date: d.DayDate.Format("2006-01-02"), Sessions: make([]SessionDTO, 0, len(d.Sessions))}
	for _, s := range d.Sessions {
		out.Sessions = append(out.Sessions, sessionDTO(s))
	}
	return out
}
