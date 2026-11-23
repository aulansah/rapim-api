package user

import (
	"errors"

	"github.com/gofiber/fiber/v2"

	"github.com/aulansah/rapim-api/internal/middleware"
	"github.com/aulansah/rapim-api/internal/platform/httpx"
	"github.com/aulansah/rapim-api/internal/platform/validation"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes expects a router that is already behind the Auth middleware.
func (h *Handler) Routes(r fiber.Router) {
	r.Get("/profile", h.getProfile)
	r.Patch("/profile", h.updateProfile)
	r.Get("/settings", h.getSettings)
	r.Put("/settings", h.putSettings)
}

func mapErr(err error) error {
	if errors.Is(err, ErrNotFound) {
		return httpx.NotFound("user not found")
	}
	return err
}

func (h *Handler) getProfile(c *fiber.Ctx) error {
	p, err := h.svc.Profile(c.Context(), middleware.UserID(c))
	if err != nil {
		return mapErr(err)
	}
	return c.JSON(p)
}

func (h *Handler) updateProfile(c *fiber.Ctx) error {
	var in UpdateProfileInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	p, err := h.svc.UpdateProfile(c.Context(), middleware.UserID(c), in)
	if err != nil {
		return mapErr(err)
	}
	return c.JSON(p)
}

func (h *Handler) getSettings(c *fiber.Ctx) error {
	s, err := h.svc.Settings(c.Context(), middleware.UserID(c))
	if err != nil {
		return mapErr(err)
	}
	return c.JSON(s)
}

func (h *Handler) putSettings(c *fiber.Ctx) error {
	var in SettingsDTO
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	s, err := h.svc.SaveSettings(c.Context(), middleware.UserID(c), in)
	if err != nil {
		return mapErr(err)
	}
	return c.JSON(s)
}
