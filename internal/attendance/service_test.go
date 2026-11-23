package attendance

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/aulansah/rapim-api/internal/config"
)

type fakeRepo struct {
	left  int
	calls int
}

func (f *fakeRepo) ListSlots(context.Context) ([]Slot, error)                { return nil, nil }
func (f *fakeRepo) ListRecords(context.Context, uuid.UUID) ([]Record, error) { return nil, nil }
func (f *fakeRepo) CheckInNext(_ context.Context, uid uuid.UUID, d *float64, at time.Time) (*Slot, *Record, error) {
	f.calls++
	if f.left == 0 {
		return nil, nil, ErrNothingPending
	}
	f.left--
	s := &Slot{Title: "Day 1", Subtitle: "1 November"}
	return s, &Record{UserID: uid, CheckedInAt: at, DistanceM: d}, nil
}

var venue = config.Venue{Name: "V", Lat: -6.230515, Lng: 106.818002, RadiusMeters: 300}

func ptr(f float64) *float64 { return &f }

func TestCheckInTable(t *testing.T) {
	uid := uuid.New()
	good := ExpectedQR(uid)
	tests := []struct {
		name     string
		geofence bool
		left     int
		in       CheckInInput
		wantCode string
		wantDB   bool // should the repository be touched?
		wantOK   bool
	}{
		{"wrong QR never reaches the DB", true, 1, CheckInInput{QRValue: "nope", Lat: ptr(-6.2305), Lng: ptr(106.818)}, CodeInvalidQR, false, false},
		{"location required when geofence on", true, 1, CheckInInput{QRValue: good}, CodeLocationRequired, false, false},
		{"invalid coordinates count as missing", true, 1, CheckInInput{QRValue: good, Lat: ptr(999), Lng: ptr(0)}, CodeLocationRequired, false, false},
		{"far away is rejected", true, 1, CheckInInput{QRValue: good, Lat: ptr(-6.30), Lng: ptr(106.90)}, CodeOutsideGeofence, false, false},
		{"inside radius succeeds", true, 1, CheckInInput{QRValue: good, Lat: ptr(-6.2306), Lng: ptr(106.8181)}, CodeOK, true, true},
		{"geofence disabled ignores location", false, 1, CheckInInput{QRValue: good}, CodeOK, true, true},
		{"nothing pending", false, 0, CheckInInput{QRValue: good}, CodeNothingPending, true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{left: tc.left}
			svc := NewService(repo, nil, venue, tc.geofence)
			res, err := svc.CheckIn(context.Background(), uid, tc.in)
			require.NoError(t, err)
			require.Equal(t, tc.wantCode, res.Code)
			require.Equal(t, tc.wantOK, res.Success)
			require.Equal(t, tc.wantDB, repo.calls > 0)
			if tc.wantCode == CodeOutsideGeofence {
				require.NotNil(t, res.DistanceMeters)
				require.Greater(t, *res.DistanceMeters, float64(venue.RadiusMeters))
				require.Equal(t, venue.RadiusMeters, res.RadiusMeters)
			}
			if tc.wantOK {
				require.NotNil(t, res.Record)
				require.Equal(t, "present", res.Record.Status)
			}
		})
	}
}

func TestQRIsPerUser(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	require.NotEqual(t, ExpectedQR(a), ExpectedQR(b))
	svc := NewService(&fakeRepo{left: 1}, nil, venue, false)
	res, err := svc.CheckIn(context.Background(), a, CheckInInput{QRValue: ExpectedQR(b)}) // someone else's QR
	require.NoError(t, err)
	require.Equal(t, CodeInvalidQR, res.Code)
}

func TestOutsideGeofenceErrorIsTyped(t *testing.T) {
	var err error = &OutsideGeofenceError{DistanceMeters: 512, RadiusMeters: 300}
	var target *OutsideGeofenceError
	require.True(t, errors.As(err, &target))
	require.Equal(t, 300, target.RadiusMeters)
}

func TestDistance(t *testing.T) {
	svc := NewService(&fakeRepo{}, nil, venue, true)
	d, err := svc.Distance(venue.Lat, venue.Lng)
	require.NoError(t, err)
	require.True(t, d.Inside)
	require.InDelta(t, 0, d.DistanceMeters, 0.001)
	_, err = svc.Distance(100, 0)
	require.Error(t, err)
}
