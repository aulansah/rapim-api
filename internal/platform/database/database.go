// Package database opens PostgreSQL via GORM and applies SQL migrations.
package database

import (
	"context"
	"fmt"
	"io/fs"
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func Open(dsn string, verbose bool) (*gorm.DB, error) {
	level := logger.Warn
	if verbose {
		level = logger.Info
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.New(log.New(os.Stdout, "", log.LstdFlags), logger.Config{
			SlowThreshold:             200 * time.Millisecond,
			LogLevel:                  level,
			IgnoreRecordNotFoundError: true, // "not found" is a normal outcome
			ParameterizedQueries:      true, // never print values (password hashes!) in SQL logs
		}),
		NowFunc:        func() time.Time { return time.Now().UTC() },
		TranslateError: true, // unique violation -> gorm.ErrDuplicatedKey
	})
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(20)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return db, nil
}

// Migrate applies every *.up.sql not yet recorded in schema_migrations, in
// filename order, each inside its own transaction. A Postgres advisory lock
// stops two replicas from migrating at the same time.
func Migrate(db *gorm.DB, files fs.FS) error {
	const lockID = 727274 // arbitrary app-wide constant
	return db.Connection(func(conn *gorm.DB) error {
		if err := conn.Exec("SELECT pg_advisory_lock(?)", lockID).Error; err != nil {
			return err
		}
		defer conn.Exec("SELECT pg_advisory_unlock(?)", lockID)

		if err := conn.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`).Error; err != nil {
			return err
		}
		names, err := fs.Glob(files, "*.up.sql")
		if err != nil {
			return err
		}
		sort.Strings(names)
		for _, name := range names {
			version := strings.TrimSuffix(name, ".up.sql")
			var n int64
			if err := conn.Raw("SELECT count(*) FROM schema_migrations WHERE version = ?", version).Scan(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				continue
			}
			sqlBytes, err := fs.ReadFile(files, name)
			if err != nil {
				return err
			}
			err = conn.Transaction(func(tx *gorm.DB) error {
				if err := tx.Exec(string(sqlBytes)).Error; err != nil {
					return err
				}
				return tx.Exec("INSERT INTO schema_migrations(version) VALUES (?)", version).Error
			})
			if err != nil {
				return fmt.Errorf("migration %s: %w", name, err)
			}
		}
		return nil
	})
}
