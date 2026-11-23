package geo

import (
	"math"
	"testing"
)

func TestDistanceMeters(t *testing.T) {
	tests := []struct {
		name                   string
		lat1, lng1, lat2, lng2 float64
		want, tolerance        float64
	}{
		{"same point", -6.230515, 106.818002, -6.230515, 106.818002, 0, 0.001},
		// 0.001 degree of latitude is ~111.2 m everywhere.
		{"0.001 deg latitude", 0, 0, 0.001, 0, 111.2, 0.5},
		// 1 degree of longitude at the equator is ~111.2 km.
		{"1 deg longitude at equator", 0, 0, 0, 1, 111195, 100},
		// Venue (Kuningan) to Depok city centre is roughly 20 km.
		{"venue to Depok", -6.230515, 106.818002, -6.4025, 106.7942, 19200, 1500},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DistanceMeters(tc.lat1, tc.lng1, tc.lat2, tc.lng2)
			if math.Abs(got-tc.want) > tc.tolerance {
				t.Fatalf("got %.1f m, want %.1f m (±%.1f)", got, tc.want, tc.tolerance)
			}
		})
	}
}

func TestDistanceIsSymmetric(t *testing.T) {
	a := DistanceMeters(-6.2, 106.8, -6.3, 106.9)
	b := DistanceMeters(-6.3, 106.9, -6.2, 106.8)
	if math.Abs(a-b) > 1e-6 {
		t.Fatalf("not symmetric: %v vs %v", a, b)
	}
}

func TestValidCoordinate(t *testing.T) {
	tests := []struct {
		lat, lng float64
		want     bool
	}{
		{-6.23, 106.81, true},
		{90, 180, true},
		{-90, -180, true},
		{91, 0, false},
		{0, 181, false},
		{math.NaN(), 0, false},
		{0, math.Inf(1), false},
	}
	for _, tc := range tests {
		if got := ValidCoordinate(tc.lat, tc.lng); got != tc.want {
			t.Errorf("ValidCoordinate(%v, %v) = %v, want %v", tc.lat, tc.lng, got, tc.want)
		}
	}
}
