// Package auth implements register, login, refresh-token rotation and logout.
package auth

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/aulansah/rapim-api/internal/platform/token"
	"github.com/aulansah/rapim-api/internal/user"
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrInvalidRefresh     = errors.New("invalid refresh token")
)

type RegisterInput struct {
	Name     string `json:"name" validate:"required,min=2,max=100"`
	Email    string `json:"email" validate:"required,email,max=254"`
	Password string `json:"password" validate:"required,min=8,max=72"` // bcrypt only reads 72 bytes
	JobTitle string `json:"jobTitle" validate:"max=100"`
	Company  string `json:"company" validate:"max=100"`
}

type LoginInput struct {
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required"`
}

type RefreshInput struct {
	RefreshToken string `json:"refreshToken" validate:"required"`
}

type TokenPair struct {
	AccessToken  string          `json:"accessToken"`
	RefreshToken string          `json:"refreshToken"`
	ExpiresAt    time.Time       `json:"expiresAt"`
	User         user.ProfileDTO `json:"user"`
}

// RefreshToken is the stored (hashed) refresh token.
type RefreshToken struct {
	ID        uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	UserID    uuid.UUID `gorm:"type:uuid"`
	TokenHash string
	ExpiresAt time.Time
	RevokedAt *time.Time
	CreatedAt time.Time
}

// TokenStore persists refresh tokens.
type TokenStore interface {
	Save(ctx context.Context, rt *RefreshToken) error
	// Consume atomically revokes an active token and returns its owner. It
	// returns ErrInvalidRefresh if the token is unknown, expired or already used.
	Consume(ctx context.Context, hash string, now time.Time) (uuid.UUID, error)
	// RevokeAllForToken is the reuse-detection response: someone replayed a
	// revoked token, so kill every session of that user.
	RevokeAllForToken(ctx context.Context, hash string, now time.Time) error
	Revoke(ctx context.Context, hash string, now time.Time) error
}

type gormTokens struct{ db *gorm.DB }

func NewTokenStore(db *gorm.DB) TokenStore { return &gormTokens{db: db} }

func (g *gormTokens) Save(ctx context.Context, rt *RefreshToken) error {
	return g.db.WithContext(ctx).Create(rt).Error
}

func (g *gormTokens) Consume(ctx context.Context, hash string, now time.Time) (uuid.UUID, error) {
	var rt RefreshToken
	// One conditional UPDATE ... RETURNING is atomic: of two concurrent
	// refreshes with the same token, exactly one wins.
	res := g.db.WithContext(ctx).Raw(
		`UPDATE refresh_tokens SET revoked_at = ? WHERE token_hash = ? AND revoked_at IS NULL AND expires_at > ? RETURNING *`,
		now, hash, now).Scan(&rt)
	if res.Error != nil {
		return uuid.Nil, res.Error
	}
	if res.RowsAffected == 0 {
		return uuid.Nil, ErrInvalidRefresh
	}
	return rt.UserID, nil
}

func (g *gormTokens) RevokeAllForToken(ctx context.Context, hash string, now time.Time) error {
	return g.db.WithContext(ctx).Exec(
		`UPDATE refresh_tokens SET revoked_at = ? WHERE revoked_at IS NULL AND user_id = (SELECT user_id FROM refresh_tokens WHERE token_hash = ?)`,
		now, hash).Error
}

func (g *gormTokens) Revoke(ctx context.Context, hash string, now time.Time) error {
	return g.db.WithContext(ctx).Exec(
		`UPDATE refresh_tokens SET revoked_at = ? WHERE token_hash = ? AND revoked_at IS NULL`, now, hash).Error
}

type Service struct {
	users      user.Repository
	tokens     *token.Manager
	store      TokenStore
	refreshTTL time.Duration
	now        func() time.Time
	dummyHash  []byte
}

func NewService(users user.Repository, tokens *token.Manager, store TokenStore, refreshTTL time.Duration) *Service {
	// Compared against when the email is unknown, so "no such user" and
	// "wrong password" take the same time (no user enumeration by timing).
	dummy, _ := bcrypt.GenerateFromPassword([]byte("dummy-password"), bcrypt.DefaultCost)
	return &Service{users: users, tokens: tokens, store: store, refreshTTL: refreshTTL, now: time.Now, dummyHash: dummy}
}

func (s *Service) Register(ctx context.Context, in RegisterInput) (*TokenPair, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	// Role is never taken from the request: nobody can self-register as admin.
	u := &user.User{Name: in.Name, Email: in.Email, PasswordHash: string(hash),
		Role: user.RoleAttendee, JobTitle: in.JobTitle, Company: in.Company}
	if err := s.users.Create(ctx, u); err != nil {
		return nil, err
	}
	return s.issue(ctx, u)
}

func (s *Service) Login(ctx context.Context, in LoginInput) (*TokenPair, error) {
	u, err := s.users.FindByEmail(ctx, in.Email)
	if errors.Is(err, user.ErrNotFound) {
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(in.Password))
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(in.Password)) != nil {
		return nil, ErrInvalidCredentials
	}
	return s.issue(ctx, u)
}

// Refresh rotates: the presented token is consumed and a new pair is issued.
func (s *Service) Refresh(ctx context.Context, raw string) (*TokenPair, error) {
	hash := token.Hash(raw)
	uid, err := s.store.Consume(ctx, hash, s.now())
	if errors.Is(err, ErrInvalidRefresh) {
		_ = s.store.RevokeAllForToken(ctx, hash, s.now()) // replay of a used token
		return nil, ErrInvalidRefresh
	}
	if err != nil {
		return nil, err
	}
	u, err := s.users.FindByID(ctx, uid)
	if err != nil {
		return nil, ErrInvalidRefresh
	}
	return s.issue(ctx, u)
}

func (s *Service) Logout(ctx context.Context, raw string) error {
	return s.store.Revoke(ctx, token.Hash(raw), s.now())
}

func (s *Service) issue(ctx context.Context, u *user.User) (*TokenPair, error) {
	access, exp, err := s.tokens.IssueAccess(u.ID, u.Role)
	if err != nil {
		return nil, err
	}
	raw, hash, err := token.NewRefresh()
	if err != nil {
		return nil, err
	}
	if err := s.store.Save(ctx, &RefreshToken{UserID: u.ID, TokenHash: hash, ExpiresAt: s.now().Add(s.refreshTTL)}); err != nil {
		return nil, err
	}
	return &TokenPair{AccessToken: access, RefreshToken: raw, ExpiresAt: exp, User: u.DTO()}, nil
}
