package auth

import (
	"errors"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"

	"github.com/aulansah/rapim-api/internal/platform/httpx"
	"github.com/aulansah/rapim-api/internal/platform/validation"
	"github.com/aulansah/rapim-api/internal/user"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes mounts /auth/*. The limiter slows password guessing per IP.
func (h *Handler) Routes(r fiber.Router, perMinute int) {
	g := r.Group("/auth", limiter.New(limiter.Config{
		Max:        perMinute,
		Expiration: time.Minute,
		LimitReached: func(*fiber.Ctx) error {
			return httpx.New(fiber.StatusTooManyRequests, "rate_limited", "too many attempts, try again later")
		},
	}))
	g.Post("/register", h.register)
	g.Post("/login", h.login)
	g.Post("/refresh", h.refresh)
	g.Post("/logout", h.logout)
}

func mapErr(err error) error {
	switch {
	case errors.Is(err, ErrInvalidCredentials):
		return httpx.Unauthorized("invalid email or password")
	case errors.Is(err, ErrInvalidRefresh):
		return httpx.Unauthorized("invalid refresh token")
	case errors.Is(err, user.ErrEmailTaken):
		return httpx.Conflict("email already registered")
	}
	return err
}

func (h *Handler) register(c *fiber.Ctx) error {
	var in RegisterInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	pair, err := h.svc.Register(c.Context(), in)
	if err != nil {
		return mapErr(err)
	}
	return c.Status(fiber.StatusCreated).JSON(pair)
}

func (h *Handler) login(c *fiber.Ctx) error {
	var in LoginInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	pair, err := h.svc.Login(c.Context(), in)
	if err != nil {
		return mapErr(err)
	}
	return c.JSON(pair)
}

func (h *Handler) refresh(c *fiber.Ctx) error {
	var in RefreshInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	pair, err := h.svc.Refresh(c.Context(), in.RefreshToken)
	if err != nil {
		return mapErr(err)
	}
	return c.JSON(pair)
}

func (h *Handler) logout(c *fiber.Ctx) error {
	var in RefreshInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	if err := h.svc.Logout(c.Context(), in.RefreshToken); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
