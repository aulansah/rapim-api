// Package logger builds the process-wide zap logger.
package logger

import "go.uber.org/zap"

// New returns a console logger for development and JSON for production.
func New(production bool) (*zap.Logger, error) {
	if production {
		return zap.NewProduction()
	}
	return zap.NewDevelopment()
}
