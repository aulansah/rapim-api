// Command api starts the RAPIM REST API.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"

	"github.com/aulansah/rapim-api/internal/config"
	"github.com/aulansah/rapim-api/internal/platform/cache"
	"github.com/aulansah/rapim-api/internal/platform/database"
	"github.com/aulansah/rapim-api/internal/platform/logger"
	"github.com/aulansah/rapim-api/internal/seed"
	"github.com/aulansah/rapim-api/internal/server"
	"github.com/aulansah/rapim-api/migrations"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log, err := logger.New(cfg.IsProduction())
	if err != nil {
		return err
	}
	defer log.Sync() //nolint:errcheck

	db, err := database.Open(cfg.DatabaseURL, !cfg.IsProduction() && os.Getenv("SQL_DEBUG") == "1")
	if err != nil {
		return err
	}
	if cfg.AutoMigrate {
		if err := database.Migrate(db, migrations.FS); err != nil {
			return err
		}
		log.Info("migrations applied")
	}
	if cfg.Seed {
		if err := seed.Run(context.Background(), db); err != nil {
			return fmt.Errorf("seed: %w", err)
		}
		log.Info("seed checked", zap.String("demo_password", seed.DemoPassword))
	}

	var c cache.Cache = cache.Noop{}
	if cfg.RedisURL != "" {
		rc, err := cache.NewRedis(cfg.RedisURL)
		if err != nil {
			// Redis is an optimisation: degrade, don't die.
			log.Warn("redis unavailable, running without cache", zap.Error(err))
		} else {
			defer rc.Close()
			c = rc
			log.Info("redis cache enabled")
		}
	}

	app := server.New(server.Deps{Cfg: cfg, Log: log, DB: db, Cache: c})

	errCh := make(chan error, 1)
	go func() { errCh <- app.Listen(":" + cfg.Port) }()
	log.Info("rapim-api listening", zap.String("port", cfg.Port), zap.String("env", cfg.AppEnv))

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case <-stop:
		log.Info("shutting down")
		if err := app.ShutdownWithTimeout(10 * time.Second); err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
	}
	return nil
}
