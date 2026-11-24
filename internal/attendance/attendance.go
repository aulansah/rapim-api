// Package attendance implements presence: QR + geofenced check-in per slot.
package attendance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/aulansah/rapim-api/internal/config"
	"github.com/aulansah/rapim-api/internal/geo"
	"github.com/aulansah/rapim-api/internal/platform/dbx"
	"github.com/aulansah/rapim-api/internal/user"
)

// Result codes returned to the app in CheckInResponse.Code.
const (
	CodeOK               = "ok"
	CodeInvalidQR        = "invalid_qr"
	CodeLocationRequired = "location_required"
	CodeOutsideGeofence  = "outside_geofence"
	CodeNothingPending   = "nothing_pending"
)

// Sentinel rejections: normal business outcomes, not server errors.
var (
	ErrInvalidQR        = errors.New("invalid qr")
	ErrLocationRequired = errors.New("location required")
	ErrNothingPending   = errors.New("nothing pending")
)

// OutsideGeofenceError is a typed error because it carries data (distance).
type OutsideGeofenceError struct {
	DistanceMeters float64
	RadiusMeters   int
}

func (e *OutsideGeofenceError) Error() string {
	return fmt.Sprintf("outside geofence: %.0f m > %d m", e.DistanceMeters, e.RadiusMeters)
}

type Slot struct {
	dbx.Base
	Title     string
	Subtitle  string
	SortOrder int
}

func (Slot) TableName() string { return "attendance_slots" }

type Record struct {
	ID          uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	UserID      uuid.UUID `gorm:"type:uuid"`
	SlotID      uuid.UUID `gorm:"type:uuid"`
	CheckedInAt time.Time
	DistanceM   *float64
}

func (Record) TableName() string { return "attendance_records" }

// ---- API shapes ----

type RecordDTO struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Subtitle    string     `json:"subtitle"`
	Status      string     `json:"status"`
	CheckedInAt *time.Time `json:"checkedInAt,omitempty"`
}

type PresenceDTO struct {
	UserName string `json:"userName"`
	QRValue  string `json:"qrValue"`
}

type CheckInInput struct {
	QRValue string   `json:"qrValue" validate:"required,max=200"`
	Lat     *float64 `json:"lat"`
	Lng     *float64 `json:"lng"`
}

type CheckInResponse struct {
	Success        bool       `json:"success"`
	Code           string     `json:"code"`
	Message        string     `json:"message"`
	DistanceMeters *float64   `json:"distanceMeters,omitempty"`
	RadiusMeters   int        `json:"radiusMeters,omitempty"`
	Record         *RecordDTO `json:"record,omitempty"`
}

type LocationDTO struct {
	Name         string  `json:"name"`
	Lat          float64 `json:"lat"`
	Lng          float64 `json:"lng"`
	RadiusMeters int     `json:"radiusMeters"`
}

type DistanceDTO struct {
	DistanceMeters float64 `json:"distanceMeters"`
	RadiusMeters   int     `json:"radiusMeters"`
	Inside         bool    `json:"inside"`
}

// ---- repository ----

type Repository interface {
	ListSlots(ctx context.Context) ([]Slot, error)
	ListRecords(ctx context.Context, uid uuid.UUID) ([]Record, error)
	// CheckInNext records a check-in for the user's first slot without a record.
	CheckInNext(ctx context.Context, uid uuid.UUID, distance *float64, at time.Time) (*Slot, *Record, error)
}

type gormRepo struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) Repository { return &gormRepo{db: db} }

func (r *gormRepo) ListSlots(ctx context.Context) ([]Slot, error) {
	var out []Slot
	return out, r.db.WithContext(ctx).Order("sort_order ASC").Find(&out).Error
}

func (r *gormRepo) ListRecords(ctx context.Context, uid uuid.UUID) ([]Record, error) {
	var out []Record
	return out, r.db.WithContext(ctx).Where("user_id = ?", uid).Find(&out).Error
}

var errSlotTaken = errors.New("slot taken concurrently")

// CheckInNext picks the user's first slot without a record and inserts one.
// UNIQUE(user_id, slot_id) means two simultaneous scans can pick the same slot
// but only one insert wins; the loser retries and takes the next slot, so a
// double-tap never consumes two slots and never wrongly reports "nothing pending".
func (r *gormRepo) CheckInNext(ctx context.Context, uid uuid.UUID, distance *float64, at time.Time) (*Slot, *Record, error) {
	for attempt := 0; attempt < 5; attempt++ {
		var slot Slot
		var rec Record
		err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			err := tx.Raw(`SELECT s.* FROM attendance_slots s
				WHERE s.deleted_at IS NULL
				  AND NOT EXISTS (SELECT 1 FROM attendance_records r WHERE r.slot_id = s.id AND r.user_id = ?)
				ORDER BY s.sort_order LIMIT 1`, uid).Scan(&slot).Error
			if err != nil {
				return err
			}
			if slot.ID == uuid.Nil {
				return ErrNothingPending
			}
			rec = Record{UserID: uid, SlotID: slot.ID, CheckedInAt: at, DistanceM: distance}
			if err := tx.Create(&rec).Error; err != nil {
				if errors.Is(err, gorm.ErrDuplicatedKey) {
					return errSlotTaken
				}
				return err
			}
			return nil
		})
		switch {
		case err == nil:
			return &slot, &rec, nil
		case errors.Is(err, errSlotTaken):
			continue
		default:
			return nil, nil, err
		}
	}
	return nil, nil, ErrNothingPending
}

// ---- service ----

type UserLookup interface {
	FindByID(ctx context.Context, id uuid.UUID) (*user.User, error)
}

type Service struct {
	repo     Repository
	users    UserLookup
	venue    config.Venue
	geofence bool
	now      func() time.Time
}

func NewService(repo Repository, users UserLookup, venue config.Venue, geofence bool) *Service {
	return &Service{repo: repo, users: users, venue: venue, geofence: geofence, now: time.Now}
}

// ExpectedQR is the token a user's QR must carry. In production this would be
// a signed, rotating token; here it is deterministic so it is easy to demo.
func ExpectedQR(uid uuid.UUID) string { return "RAPIM-ATTENDANCE:" + uid.String() }

func (s *Service) Presence(ctx context.Context, uid uuid.UUID) (PresenceDTO, error) {
	u, err := s.users.FindByID(ctx, uid)
	if err != nil {
		return PresenceDTO{}, err
	}
	return PresenceDTO{UserName: u.Name, QRValue: ExpectedQR(uid)}, nil
}

func (s *Service) List(ctx context.Context, uid uuid.UUID) ([]RecordDTO, error) {
	slots, err := s.repo.ListSlots(ctx)
	if err != nil {
		return nil, err
	}
	recs, err := s.repo.ListRecords(ctx, uid)
	if err != nil {
		return nil, err
	}
	bySlot := make(map[uuid.UUID]Record, len(recs))
	for _, r := range recs {
		bySlot[r.SlotID] = r
	}
	out := make([]RecordDTO, 0, len(slots))
	for _, sl := range slots {
		if r, ok := bySlot[sl.ID]; ok {
			out = append(out, presentDTO(sl, r))
		} else {
			out = append(out, RecordDTO{ID: sl.ID.String(), Title: sl.Title,
				Subtitle: sl.Subtitle + " · Belum presensi", Status: "pending"})
		}
	}
	return out, nil
}

// CheckIn validates in a fixed order: QR, then location, then geofence, then
// writes. Cheap checks first; the database is touched only when all pass.
// Rejections come back as (response, nil) so the HTTP layer returns 200 +
// success=false; only unexpected failures are returned as errors.
func (s *Service) CheckIn(ctx context.Context, uid uuid.UUID, in CheckInInput) (CheckInResponse, error) {
	reject := func(code, msg string) (CheckInResponse, error) {
		return CheckInResponse{Code: code, Message: msg}, nil
	}
	if in.QRValue != ExpectedQR(uid) {
		return reject(CodeInvalidQR, "QR Code tidak valid. Silakan pindai QR Code presensi yang tersedia di lokasi acara.")
	}
	var distance *float64
	if s.geofence {
		if in.Lat == nil || in.Lng == nil || !geo.ValidCoordinate(*in.Lat, *in.Lng) {
			return reject(CodeLocationRequired, "Lokasi diperlukan untuk presensi. Silakan aktifkan GPS dan izinkan akses lokasi.")
		}
		d := geo.DistanceMeters(*in.Lat, *in.Lng, s.venue.Lat, s.venue.Lng)
		distance = &d
		if d > float64(s.venue.RadiusMeters) {
			return CheckInResponse{
				Code:           CodeOutsideGeofence,
				Message:        fmt.Sprintf("Anda berada %.0f m dari lokasi acara. Presensi hanya dapat dilakukan dalam radius %d m.", d, s.venue.RadiusMeters),
				DistanceMeters: &d,
				RadiusMeters:   s.venue.RadiusMeters,
			}, nil
		}
	}
	slot, rec, err := s.repo.CheckInNext(ctx, uid, distance, s.now().UTC())
	if errors.Is(err, ErrNothingPending) {
		return reject(CodeNothingPending, "Tidak ada sesi presensi yang tersedia saat ini.")
	}
	if err != nil {
		return CheckInResponse{}, err
	}
	dto := presentDTO(*slot, *rec)
	return CheckInResponse{Success: true, Code: CodeOK, Message: "Presensi berhasil dicatat.", Record: &dto}, nil
}

func (s *Service) Location() LocationDTO {
	return LocationDTO{Name: s.venue.Name, Lat: s.venue.Lat, Lng: s.venue.Lng, RadiusMeters: s.venue.RadiusMeters}
}

func (s *Service) Distance(lat, lng float64) (DistanceDTO, error) {
	if !geo.ValidCoordinate(lat, lng) {
		return DistanceDTO{}, ErrLocationRequired
	}
	d := geo.DistanceMeters(lat, lng, s.venue.Lat, s.venue.Lng)
	return DistanceDTO{DistanceMeters: d, RadiusMeters: s.venue.RadiusMeters, Inside: d <= float64(s.venue.RadiusMeters)}, nil
}

var jakarta = func() *time.Location {
	l, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		return time.FixedZone("WIB", 7*3600)
	}
	return l
}()

func presentDTO(sl Slot, r Record) RecordDTO {
	t := r.CheckedInAt
	return RecordDTO{ID: sl.ID.String(), Title: sl.Title,
		Subtitle: fmt.Sprintf("%s · Hadir %s", sl.Subtitle, t.In(jakarta).Format("15.04")),
		Status:   "present", CheckedInAt: &t}
}
