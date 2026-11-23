// Package qa implements "Ask the BoE" questions (with upvotes) and Help FAQs.
package qa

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
	KindAskBoe = "askboe"
	KindHelp   = "help"
)

var ErrNotFound = errors.New("question not found")

type Question struct {
	dbx.Base
	Kind       string
	Question   string
	Answer     string
	AnsweredBy string
	AnsweredAt *time.Time
	AuthorID   *uuid.UUID `gorm:"type:uuid"`
	Upvotes    int
}

type Upvote struct {
	QuestionID uuid.UUID `gorm:"type:uuid;primaryKey"`
	UserID     uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt  time.Time
}

func (Upvote) TableName() string { return "question_upvotes" }

type ItemDTO struct {
	ID       string `json:"id"`
	Question string `json:"question"`
	Meta     string `json:"meta"`
	Answer   string `json:"answer,omitempty"`
	Upvotes  int    `json:"upvotes"`
	Answered bool   `json:"answered"`
	Upvoted  bool   `json:"upvoted"`
}

type AskInput struct {
	Question string `json:"question" validate:"required,min=5,max=500"`
}

type AnswerInput struct {
	Answer     string `json:"answer" validate:"required,min=2,max=2000"`
	AnsweredBy string `json:"answeredBy" validate:"required,max=100"`
}

type Repository interface {
	List(ctx context.Context, kind string) ([]Question, error)
	Create(ctx context.Context, q *Question) error
	Get(ctx context.Context, id uuid.UUID) (*Question, error)
	SetAnswer(ctx context.Context, id uuid.UUID, answer, by string, at time.Time) (*Question, error)
	// AddUpvote returns the question after voting. Voting twice changes nothing.
	AddUpvote(ctx context.Context, qid, uid uuid.UUID) (*Question, error)
	RemoveUpvote(ctx context.Context, qid, uid uuid.UUID) (*Question, error)
	UpvotedBy(ctx context.Context, uid uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error)
}

type gormRepo struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) Repository { return &gormRepo{db: db} }

func (r *gormRepo) List(ctx context.Context, kind string) ([]Question, error) {
	var out []Question
	q := r.db.WithContext(ctx).Where("kind = ?", kind)
	if kind == KindAskBoe {
		q = q.Order("upvotes DESC, created_at DESC")
	} else {
		q = q.Order("created_at ASC")
	}
	return out, q.Find(&out).Error
}

func (r *gormRepo) Create(ctx context.Context, q *Question) error {
	return r.db.WithContext(ctx).Create(q).Error
}

func (r *gormRepo) Get(ctx context.Context, id uuid.UUID) (*Question, error) {
	var q Question
	if err := r.db.WithContext(ctx).First(&q, "id = ? AND kind = ?", id, KindAskBoe).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &q, nil
}

func (r *gormRepo) SetAnswer(ctx context.Context, id uuid.UUID, answer, by string, at time.Time) (*Question, error) {
	res := r.db.WithContext(ctx).Model(&Question{}).Where("id = ? AND kind = ?", id, KindAskBoe).
		Updates(map[string]any{"answer": answer, "answered_by": by, "answered_at": at})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return r.Get(ctx, id)
}

// AddUpvote inserts the vote and bumps the counter in ONE transaction.
// ON CONFLICT DO NOTHING makes the call idempotent: only a real insert
// (RowsAffected == 1) increments the counter, even with concurrent requests.
func (r *gormRepo) AddUpvote(ctx context.Context, qid, uid uuid.UUID) (*Question, error) {
	if _, err := r.Get(ctx, qid); err != nil {
		return nil, err
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec(`INSERT INTO question_upvotes (question_id, user_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, qid, uid)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			return tx.Exec(`UPDATE questions SET upvotes = upvotes + 1 WHERE id = ?`, qid).Error
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return r.Get(ctx, qid)
}

func (r *gormRepo) RemoveUpvote(ctx context.Context, qid, uid uuid.UUID) (*Question, error) {
	if _, err := r.Get(ctx, qid); err != nil {
		return nil, err
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec(`DELETE FROM question_upvotes WHERE question_id = ? AND user_id = ?`, qid, uid)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			return tx.Exec(`UPDATE questions SET upvotes = GREATEST(upvotes - 1, 0) WHERE id = ?`, qid).Error
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return r.Get(ctx, qid)
}

func (r *gormRepo) UpvotedBy(ctx context.Context, uid uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	var votes []Upvote
	if err := r.db.WithContext(ctx).Where("user_id = ? AND question_id IN ?", uid, ids).Find(&votes).Error; err != nil {
		return nil, err
	}
	for _, v := range votes {
		out[v.QuestionID] = true
	}
	return out, nil
}

type Service struct{ repo Repository }

func NewService(repo Repository) *Service { return &Service{repo: repo} }

func (s *Service) List(ctx context.Context, kind string, uid uuid.UUID) ([]ItemDTO, error) {
	rows, err := s.repo.List(ctx, kind)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, q := range rows {
		ids[i] = q.ID
	}
	voted, err := s.repo.UpvotedBy(ctx, uid, ids)
	if err != nil {
		return nil, err
	}
	out := make([]ItemDTO, 0, len(rows))
	for _, q := range rows {
		out = append(out, toDTO(q, voted[q.ID]))
	}
	return out, nil
}

func (s *Service) Ask(ctx context.Context, uid uuid.UUID, in AskInput) (ItemDTO, error) {
	q := &Question{Kind: KindAskBoe, Question: strings.TrimSpace(in.Question), AuthorID: &uid}
	if err := s.repo.Create(ctx, q); err != nil {
		return ItemDTO{}, err
	}
	return toDTO(*q, false), nil
}

func (s *Service) Upvote(ctx context.Context, qid, uid uuid.UUID) (ItemDTO, error) {
	q, err := s.repo.AddUpvote(ctx, qid, uid)
	if err != nil {
		return ItemDTO{}, err
	}
	return toDTO(*q, true), nil
}

func (s *Service) Unvote(ctx context.Context, qid, uid uuid.UUID) (ItemDTO, error) {
	q, err := s.repo.RemoveUpvote(ctx, qid, uid)
	if err != nil {
		return ItemDTO{}, err
	}
	return toDTO(*q, false), nil
}

func (s *Service) Answer(ctx context.Context, qid uuid.UUID, in AnswerInput) (ItemDTO, error) {
	q, err := s.repo.SetAnswer(ctx, qid, in.Answer, in.AnsweredBy, time.Now().UTC())
	if err != nil {
		return ItemDTO{}, err
	}
	return toDTO(*q, false), nil
}

func toDTO(q Question, upvoted bool) ItemDTO {
	meta := q.Answer // Help FAQs keep their answer text in `answer`, shown as meta.
	answered := q.AnsweredAt != nil
	if q.Kind == KindAskBoe {
		meta = "Menunggu jawaban dari BoE"
		if answered {
			meta = "Dijawab oleh " + q.AnsweredBy
		}
	}
	return ItemDTO{ID: q.ID.String(), Question: q.Question, Meta: meta, Answer: q.Answer,
		Upvotes: q.Upvotes, Answered: answered, Upvoted: upvoted}
}
