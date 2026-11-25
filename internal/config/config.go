// Package config loads runtime settings with Viper (env vars, optional .env).
package config

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/viper"
)

type Venue struct {
	Name         string
	Lat          float64
	Lng          float64
	RadiusMeters int
}

type Config struct {
	AppEnv      string
	Port        string
	DatabaseURL string
	RedisURL    string // empty = cache disabled (no-op)
	JWTSecret   string
	AccessTTL   time.Duration
	RefreshTTL  time.Duration
	CORSOrigins string
	// ProxyHeader names the header a trusted reverse proxy (Render, nginx) uses
	// for the client IP, e.g. X-Forwarded-For. Empty = use the TCP peer address.
	ProxyHeader     string
	AutoMigrate     bool
	Seed            bool
	GeofenceEnabled bool
	Venue           Venue
}

func (c Config) IsProduction() bool { return c.AppEnv == "production" }

// Load reads configuration. Environment variables always win over .env.
func Load() (Config, error) {
	v := viper.New()
	v.SetConfigFile(".env")
	v.SetConfigType("env")
	_ = v.ReadInConfig() // .env is optional
	v.AutomaticEnv()
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	v.SetDefault("APP_ENV", "development")
	v.SetDefault("PORT", "8080")
	v.SetDefault("DATABASE_URL", "postgres://rapim:rapim@localhost:5432/rapim?sslmode=disable")
	v.SetDefault("REDIS_URL", "")
	v.SetDefault("JWT_SECRET", "dev-only-secret-change-me-please-32-bytes")
	v.SetDefault("ACCESS_TTL", "15m")
	v.SetDefault("REFRESH_TTL", "720h")
	v.SetDefault("CORS_ORIGINS", "*")
	v.SetDefault("PROXY_HEADER", "")
	v.SetDefault("AUTO_MIGRATE", true)
	v.SetDefault("SEED", false)
	v.SetDefault("GEOFENCE_ENABLED", true)
	v.SetDefault("VENUE_NAME", "Auditorium, Telkom Landmark Tower")
	v.SetDefault("VENUE_LAT", -6.230515)
	v.SetDefault("VENUE_LNG", 106.818002)
	v.SetDefault("VENUE_RADIUS_M", 300)

	cfg := Config{
		AppEnv:          v.GetString("APP_ENV"),
		Port:            v.GetString("PORT"),
		DatabaseURL:     v.GetString("DATABASE_URL"),
		RedisURL:        v.GetString("REDIS_URL"),
		JWTSecret:       v.GetString("JWT_SECRET"),
		AccessTTL:       v.GetDuration("ACCESS_TTL"),
		RefreshTTL:      v.GetDuration("REFRESH_TTL"),
		CORSOrigins:     v.GetString("CORS_ORIGINS"),
		ProxyHeader:     v.GetString("PROXY_HEADER"),
		AutoMigrate:     v.GetBool("AUTO_MIGRATE"),
		Seed:            v.GetBool("SEED"),
		GeofenceEnabled: v.GetBool("GEOFENCE_ENABLED"),
		Venue: Venue{
			Name:         v.GetString("VENUE_NAME"),
			Lat:          v.GetFloat64("VENUE_LAT"),
			Lng:          v.GetFloat64("VENUE_LNG"),
			RadiusMeters: v.GetInt("VENUE_RADIUS_M"),
		},
	}
	return cfg, cfg.validate()
}

func (c Config) validate() error {
	var errs []error
	if c.AccessTTL <= 0 || c.RefreshTTL <= 0 {
		errs = append(errs, errors.New("ACCESS_TTL and REFRESH_TTL must be positive durations"))
	}
	if c.IsProduction() {
		if len(c.JWTSecret) < 32 || strings.HasPrefix(c.JWTSecret, "dev-only") {
			errs = append(errs, errors.New("JWT_SECRET must be a real secret of at least 32 chars in production"))
		}
		if c.CORSOrigins == "*" {
			errs = append(errs, errors.New("CORS_ORIGINS must not be * in production"))
		}
	}
	if c.Venue.RadiusMeters <= 0 {
		errs = append(errs, fmt.Errorf("VENUE_RADIUS_M must be > 0, got %d", c.Venue.RadiusMeters))
	}
	return errors.Join(errs...)
}
