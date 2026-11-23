// Package httpx holds the HTTP error model and small response helpers.
package httpx

import (
	"errors"
	"net/http"

	"github.com/gofiber/fiber/v2"
	"go.uber.org/zap"
)

// AppError is the one error type handlers return. Services return plain
// sentinel errors; handlers map them to AppError so the domain stays HTTP-free.
type AppError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"error"`
	Details any    `json:"details,omitempty"`
}

func (e *AppError) Error() string { return e.Message }

func New(status int, code, msg string) *AppError {
	return &AppError{Status: status, Code: code, Message: msg}
}

func BadRequest(msg string) *AppError   { return New(http.StatusBadRequest, "bad_request", msg) }
func Unauthorized(msg string) *AppError { return New(http.StatusUnauthorized, "unauthorized", msg) }
func Forbidden(msg string) *AppError    { return New(http.StatusForbidden, "forbidden", msg) }
func NotFound(msg string) *AppError     { return New(http.StatusNotFound, "not_found", msg) }
func Conflict(msg string) *AppError     { return New(http.StatusConflict, "conflict", msg) }
func Validation(details any) *AppError {
	return &AppError{Status: http.StatusUnprocessableEntity, Code: "validation_failed", Message: "validation failed", Details: details}
}

// ErrorHandler is Fiber's central error handler: every error, including
// panics recovered by middleware, leaves the API in the same JSON shape.
func ErrorHandler(log *zap.Logger) fiber.ErrorHandler {
	return func(c *fiber.Ctx, err error) error {
		var ae *AppError
		if errors.As(err, &ae) {
			return c.Status(ae.Status).JSON(ae)
		}
		var fe *fiber.Error
		if errors.As(err, &fe) {
			code := "http_error"
			if fe.Code == http.StatusNotFound {
				code = "not_found"
			}
			return c.Status(fe.Code).JSON(&AppError{Code: code, Message: fe.Message})
		}
		log.Error("unhandled error", zap.Error(err), zap.String("path", c.Path()))
		return c.Status(http.StatusInternalServerError).JSON(&AppError{Code: "internal", Message: "internal server error"})
	}
}
