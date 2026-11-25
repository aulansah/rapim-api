package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("APP_ENV", "")
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, "8080", cfg.Port)
	require.True(t, cfg.GeofenceEnabled)
	require.Equal(t, 300, cfg.Venue.RadiusMeters)
}

func TestEnvOverrides(t *testing.T) {
	t.Setenv("PORT", "9999")
	t.Setenv("GEOFENCE_ENABLED", "false")
	t.Setenv("VENUE_RADIUS_M", "150")
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, "9999", cfg.Port)
	require.False(t, cfg.GeofenceEnabled)
	require.Equal(t, 150, cfg.Venue.RadiusMeters)
	require.Empty(t, cfg.ProxyHeader)

	t.Setenv("PROXY_HEADER", "X-Forwarded-For")
	cfg, err = Load()
	require.NoError(t, err)
	require.Equal(t, "X-Forwarded-For", cfg.ProxyHeader)
}

func TestProductionRefusesWeakConfig(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	_, err := Load() // default dev secret + CORS "*"
	require.Error(t, err)
	require.Contains(t, err.Error(), "JWT_SECRET")
	require.Contains(t, err.Error(), "CORS_ORIGINS")

	t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef-real")
	t.Setenv("CORS_ORIGINS", "https://rapim.example.com")
	_, err = Load()
	require.NoError(t, err)
}
