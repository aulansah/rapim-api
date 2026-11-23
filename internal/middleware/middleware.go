// Package middleware has the cross-cutting Fiber handlers: auth, roles, logging.
package middleware

import (
	"errors"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/aulansah/rapim-api/internal/platform/httpx"
	"github.com/aulansah/rapim-api/internal/platform/token"
)

const (
	localUserID = "userID"
	localRole   = "role"
)

// Auth requires "Authorization: Bearer <jwt>" and stores the identity in the
// request context for handlers to read via UserID / Role.
func Auth(tokens *token.Manager) fiber.Handler {
	return func(c *fiber.Ctx) error {
		h := c.Get("Authorization")
		raw, ok := strings.CutPrefix(h, "Bearer ")
		if !ok || raw == "" {
			return httpx.Unauthorized("missing bearer token")
		}
		claims, err := tokens.ParseAccess(raw)
		if err != nil {
			return httpx.Unauthorized("invalid or expired token")
		}
		id, err := uuid.Parse(claims.Subject)
		if err != nil {
			return httpx.Unauthorized("invalid token subject")
		}
		c.Locals(localUserID, id)
		c.Locals(localRole, claims.Role)
		return c.Next()
	}
}

func RequireRole(role string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if Role(c) != role {
			return httpx.Forbidden("insufficient permissions")
		}
		return c.Next()
	}
}

// UserID returns the authenticated user's id. Only valid behind Auth.
func UserID(c *fiber.Ctx) uuid.UUID {
	id, _ := c.Locals(localUserID).(uuid.UUID)
	return id
}

func Role(c *fiber.Ctx) string {
	r, _ := c.Locals(localRole).(string)
	return r
}

// RequestLog writes one structured line per request.
func RequestLog(log *zap.Logger) fiber.Handler {
	return func(c *fiber.Ctx) error {
		start := time.Now()
		err := c.Next()
		status := c.Response().StatusCode()
		if err != nil {
			// The error handler runs after middleware, so derive the status here.
			var ae *httpx.AppError
			var fe *fiber.Error
			switch {
			case errors.As(err, &ae):
				status = ae.Status
			case errors.As(err, &fe):
				status = fe.Code
			default:
				status = fiber.StatusInternalServerError
			}
		}
		log.Info("request",
			zap.String("method", c.Method()),
			zap.String("path", c.Path()),
			zap.Int("status", status),
			zap.Duration("took", time.Since(start)),
			zap.String("ip", c.IP()),
		)
		return err
	}
}

// ParamUUID parses a :name path parameter as a UUID; a malformed id is a 404
// (the resource cannot exist) rather than a 500.
func ParamUUID(c *fiber.Ctx, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Params(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("resource not found")
	}
	return id, nil
}
