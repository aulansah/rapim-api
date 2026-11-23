// Package notification stores broadcast notifications, per-user read state and
// registered push devices. Actual FCM delivery sits behind the Pusher interface.
package notification

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/aulansah/rapim-api/internal/platform/dbx"
)

var ErrNotFound = errors.New("notification not found")

type Notification struct {
	dbx.Base
	Title  string
	Link   string
	SentAt time.Time
}

type Device struct {
	ID           uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	UserID       uuid.UUID `gorm:"type:uuid"`
	Token        string
	Platform     string
	RegisteredAt time.Time
}

type ItemDTO struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Subtitle string    `json:"subtitle"`
	Unread   bool      `json:"unread"`
	SentAt   time.Time `json:"sentAt"`
	Link     string    `json:"link,omitempty"`
}

type PublishInput struct {
	Title string `json:"title" validate:"required,min=3,max=200"`
	Link  string `json:"link" validate:"max=200"`
}

type DeviceInput struct {
	Token    string `json:"token" validate:"required,max=4096"`
	Platform string `json:"platform" validate:"required,oneof=android ios"`
}

type DeviceDTO struct {
	Token        string    `json:"token"`
	Platform     string    `json:"platform"`
	RegisteredAt time.Time `json:"registeredAt"`
}

// Pusher delivers a push to device tokens. The default implementation only
// logs; swap in an FCM client without touching the service (dependency inversion).
type Pusher interface {
	Send(ctx context.Context, tokens []string, title, link string) error
}

type LogPusher struct{ Log *zap.Logger }

func (p LogPusher) Send(_ context.Context, tokens []string, title, link string) error {
	p.Log.Info("push (not sent: no FCM configured)", zap.Int("devices", len(tokens)), zap.String("title", title), zap.String("link", link))
	return nil
}

type Repository interface {
	List(ctx context.Context, uid uuid.UUID) ([]ItemDTO, error)
	Create(ctx context.Context, n *Notification) error
	MarkRead(ctx context.Context, id, uid uuid.UUID) (*ItemDTO, error)
	UpsertDevice(ctx context.Context, d *Device) error
	DeleteDevice(ctx context.Context, token string, uid uuid.UUID) error
	AllTokens(ctx context.Context) ([]string, error)
}

type gormRepo struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) Repository { return &gormRepo{db: db} }

type row struct {
	Notification
	ReadAt *time.Time
}

func (r *gormRepo) List(ctx context.Context, uid uuid.UUID) ([]ItemDTO, error) {
	var rows []row
	err := r.db.WithContext(ctx).Raw(`
		SELECT n.*, nr.read_at FROM notifications n
		LEFT JOIN notification_reads nr ON nr.notification_id = n.id AND nr.user_id = ?
		WHERE n.deleted_at IS NULL ORDER BY n.sent_at DESC`, uid).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]ItemDTO, 0, len(rows))
	for _, x := range rows {
		out = append(out, toDTO(x.Notification, x.ReadAt == nil))
	}
	return out, nil
}

func (r *gormRepo) Create(ctx context.Context, n *Notification) error {
	return r.db.WithContext(ctx).Create(n).Error
}

// MarkRead is idempotent (ON CONFLICT DO NOTHING): tapping twice is fine.
func (r *gormRepo) MarkRead(ctx context.Context, id, uid uuid.UUID) (*ItemDTO, error) {
	var n Notification
	if err := r.db.WithContext(ctx).First(&n, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := r.db.WithContext(ctx).Exec(
		`INSERT INTO notification_reads (notification_id, user_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, id, uid).Error; err != nil {
		return nil, err
	}
	d := toDTO(n, false)
	return &d, nil
}

// UpsertDevice: a token belongs to whoever registered it last (a phone that
// switches accounts must not keep pushing to the old user).
func (r *gormRepo) UpsertDevice(ctx context.Context, d *Device) error {
	return r.db.WithContext(ctx).Exec(`
		INSERT INTO devices (user_id, token, platform) VALUES (?, ?, ?)
		ON CONFLICT (token) DO UPDATE SET user_id = EXCLUDED.user_id, platform = EXCLUDED.platform`,
		d.UserID, d.Token, d.Platform).Error
}

func (r *gormRepo) DeleteDevice(ctx context.Context, token string, uid uuid.UUID) error {
	res := r.db.WithContext(ctx).Exec(`DELETE FROM devices WHERE token = ? AND user_id = ?`, token, uid)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepo) AllTokens(ctx context.Context) ([]string, error) {
	var out []string
	err := r.db.WithContext(ctx).Raw(`SELECT d.token FROM devices d
		JOIN user_settings s ON s.user_id = d.user_id WHERE s.push_notifications = true`).Scan(&out).Error
	return out, err
}

type Service struct {
	repo   Repository
	pusher Pusher
	now    func() time.Time
}

func NewService(repo Repository, pusher Pusher) *Service {
	return &Service{repo: repo, pusher: pusher, now: time.Now}
}

func (s *Service) List(ctx context.Context, uid uuid.UUID) ([]ItemDTO, error) {
	items, err := s.repo.List(ctx, uid)
	for i := range items {
		items[i].Subtitle = relative(s.now(), items[i].SentAt)
	}
	return items, err
}

func (s *Service) MarkRead(ctx context.Context, id, uid uuid.UUID) (ItemDTO, error) {
	d, err := s.repo.MarkRead(ctx, id, uid)
	if err != nil {
		return ItemDTO{}, err
	}
	d.Subtitle = relative(s.now(), d.SentAt)
	return *d, nil
}

// Publish stores the notification, then pushes it. A push failure is logged
// by the Pusher but does not undo the stored notification.
func (s *Service) Publish(ctx context.Context, in PublishInput) (ItemDTO, error) {
	n := &Notification{Title: in.Title, Link: in.Link, SentAt: s.now().UTC()}
	if err := s.repo.Create(ctx, n); err != nil {
		return ItemDTO{}, err
	}
	if tokens, err := s.repo.AllTokens(ctx); err == nil && len(tokens) > 0 {
		_ = s.pusher.Send(ctx, tokens, n.Title, n.Link)
	}
	d := toDTO(*n, true)
	d.Subtitle = relative(s.now(), d.SentAt)
	return d, nil
}

func (s *Service) RegisterDevice(ctx context.Context, uid uuid.UUID, in DeviceInput) (DeviceDTO, error) {
	d := &Device{UserID: uid, Token: in.Token, Platform: in.Platform}
	if err := s.repo.UpsertDevice(ctx, d); err != nil {
		return DeviceDTO{}, err
	}
	return DeviceDTO{Token: in.Token, Platform: in.Platform, RegisteredAt: s.now().UTC()}, nil
}

func (s *Service) UnregisterDevice(ctx context.Context, uid uuid.UUID, token string) error {
	return s.repo.DeleteDevice(ctx, token, uid)
}

func toDTO(n Notification, unread bool) ItemDTO {
	return ItemDTO{ID: n.ID.String(), Title: n.Title, Unread: unread, SentAt: n.SentAt, Link: n.Link}
}

// relative renders Indonesian relative time like the original app did.
func relative(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "Baru saja"
	case d < time.Hour:
		return fmt.Sprintf("%d menit lalu", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d jam lalu", int(d.Hours()))
	default:
		return fmt.Sprintf("%d hari lalu", int(d.Hours()/24))
	}
}
