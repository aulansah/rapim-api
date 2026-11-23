// Package user owns accounts, profile and per-user settings.
package user

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/aulansah/rapim-api/internal/platform/dbx"
)

const (
	RoleAttendee = "attendee"
	RoleAdmin    = "admin"
)

var (
	ErrNotFound   = errors.New("user not found")
	ErrEmailTaken = errors.New("email already registered")
)

type User struct {
	dbx.Base
	Name         string
	Email        string
	PasswordHash string `json:"-"`
	Role         string
	JobTitle     string
	Company      string
	AvatarURL    string
}

type Settings struct {
	UserID            uuid.UUID `gorm:"type:uuid;primaryKey"`
	PushNotifications bool
	DarkMode          bool
	RundownReminder   bool
	Language          string
	UpdatedAt         time.Time
}

func (Settings) TableName() string { return "user_settings" }

// ---- API shapes (camelCase, matching the Flutter client) ----

type ProfileDTO struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	FirstName string `json:"firstName"`
	Email     string `json:"email"`
	Role      string `json:"role"`
	JobTitle  string `json:"jobTitle"`
	Company   string `json:"company"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

func (u User) DTO() ProfileDTO {
	first := u.Name
	if i := strings.IndexByte(first, ' '); i > 0 {
		first = first[:i]
	}
	return ProfileDTO{ID: u.ID.String(), Name: u.Name, FirstName: first, Email: u.Email,
		Role: u.Role, JobTitle: u.JobTitle, Company: u.Company, AvatarURL: u.AvatarURL}
}

type SettingsDTO struct {
	PushNotifications bool   `json:"pushNotifications"`
	DarkMode          bool   `json:"darkMode"`
	RundownReminder   bool   `json:"rundownReminder"`
	Language          string `json:"language" validate:"required,max=30"`
	AppVersion        string `json:"appVersion,omitempty"`
}

type UpdateProfileInput struct {
	Name     *string `json:"name" validate:"omitempty,min=2,max=100"`
	JobTitle *string `json:"jobTitle" validate:"omitempty,max=100"`
	Company  *string `json:"company" validate:"omitempty,max=100"`
}

// ---- repository ----

type Repository interface {
	Create(ctx context.Context, u *User) error
	FindByEmail(ctx context.Context, email string) (*User, error)
	FindByID(ctx context.Context, id uuid.UUID) (*User, error)
	Update(ctx context.Context, u *User) error
	GetSettings(ctx context.Context, id uuid.UUID) (*Settings, error)
	SaveSettings(ctx context.Context, s *Settings) error
}

type gormRepo struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) Repository { return &gormRepo{db: db} }

// Create inserts the user and its default settings atomically.
func (r *gormRepo) Create(ctx context.Context, u *User) error {
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(u).Error; err != nil {
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return ErrEmailTaken
			}
			return err
		}
		return tx.Create(&Settings{UserID: u.ID, PushNotifications: true, RundownReminder: true, Language: "Indonesia"}).Error
	})
}

func (r *gormRepo) FindByEmail(ctx context.Context, email string) (*User, error) {
	var u User
	err := r.db.WithContext(ctx).Where("lower(email) = ?", strings.ToLower(strings.TrimSpace(email))).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &u, err
}

func (r *gormRepo) FindByID(ctx context.Context, id uuid.UUID) (*User, error) {
	var u User
	err := r.db.WithContext(ctx).First(&u, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &u, err
}

func (r *gormRepo) Update(ctx context.Context, u *User) error {
	return r.db.WithContext(ctx).Save(u).Error
}

func (r *gormRepo) GetSettings(ctx context.Context, id uuid.UUID) (*Settings, error) {
	var s Settings
	err := r.db.WithContext(ctx).First(&s, "user_id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &s, err
}

func (r *gormRepo) SaveSettings(ctx context.Context, s *Settings) error {
	return r.db.WithContext(ctx).Save(s).Error
}

// ---- service ----

type Service struct{ repo Repository }

func NewService(repo Repository) *Service { return &Service{repo: repo} }

func (s *Service) Repo() Repository { return s.repo }

func (s *Service) Profile(ctx context.Context, id uuid.UUID) (ProfileDTO, error) {
	u, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return ProfileDTO{}, err
	}
	return u.DTO(), nil
}

func (s *Service) UpdateProfile(ctx context.Context, id uuid.UUID, in UpdateProfileInput) (ProfileDTO, error) {
	u, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return ProfileDTO{}, err
	}
	if in.Name != nil {
		u.Name = strings.TrimSpace(*in.Name)
	}
	if in.JobTitle != nil {
		u.JobTitle = strings.TrimSpace(*in.JobTitle)
	}
	if in.Company != nil {
		u.Company = strings.TrimSpace(*in.Company)
	}
	if err := s.repo.Update(ctx, u); err != nil {
		return ProfileDTO{}, err
	}
	return u.DTO(), nil
}

const AppVersion = "1.0.0"

func (s *Service) Settings(ctx context.Context, id uuid.UUID) (SettingsDTO, error) {
	st, err := s.repo.GetSettings(ctx, id)
	if err != nil {
		return SettingsDTO{}, err
	}
	return toSettingsDTO(st), nil
}

func (s *Service) SaveSettings(ctx context.Context, id uuid.UUID, in SettingsDTO) (SettingsDTO, error) {
	st := &Settings{UserID: id, PushNotifications: in.PushNotifications, DarkMode: in.DarkMode,
		RundownReminder: in.RundownReminder, Language: in.Language}
	if err := s.repo.SaveSettings(ctx, st); err != nil {
		return SettingsDTO{}, err
	}
	return toSettingsDTO(st), nil
}

func toSettingsDTO(st *Settings) SettingsDTO {
	return SettingsDTO{PushNotifications: st.PushNotifications, DarkMode: st.DarkMode,
		RundownReminder: st.RundownReminder, Language: st.Language, AppVersion: AppVersion}
}
