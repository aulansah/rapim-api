// Package dbx holds shared GORM building blocks.
package dbx

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Base gives every table a UUID primary key, timestamps and soft delete.
// gorm.DeletedAt makes normal queries add "deleted_at IS NULL" automatically.
type Base struct {
	ID        uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey"`
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt gorm.DeletedAt `gorm:"index"`
}
