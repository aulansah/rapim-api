package notification

import (
	"errors"

	"github.com/gofiber/fiber/v2"

	"github.com/aulansah/rapim-api/internal/middleware"
	"github.com/aulansah/rapim-api/internal/platform/httpx"
	"github.com/aulansah/rapim-api/internal/platform/validation"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Routes(r fiber.Router) {
	r.Get("/notifications", h.list)
	r.Post("/notifications", middleware.RequireRole("admin"), h.publish)
	r.Patch("/notifications/:id/read", h.markRead)
	r.Post("/devices", h.registerDevice)
	r.Delete("/devices/:token", h.unregisterDevice)
}

func mapErr(err error) error {
	if errors.Is(err, ErrNotFound) {
		return httpx.NotFound("not found")
	}
	return err
}

func (h *Handler) list(c *fiber.Ctx) error {
	v, err := h.svc.List(c.Context(), middleware.UserID(c))
	if err != nil {
		return err
	}
	return c.JSON(v)
}

func (h *Handler) publish(c *fiber.Ctx) error {
	var in PublishInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	v, err := h.svc.Publish(c.Context(), in)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(v)
}

func (h *Handler) markRead(c *fiber.Ctx) error {
	id, err := middleware.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	v, err := h.svc.MarkRead(c.Context(), id, middleware.UserID(c))
	if err != nil {
		return mapErr(err)
	}
	return c.JSON(v)
}

func (h *Handler) registerDevice(c *fiber.Ctx) error {
	var in DeviceInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	v, err := h.svc.RegisterDevice(c.Context(), middleware.UserID(c), in)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(v)
}

func (h *Handler) unregisterDevice(c *fiber.Ctx) error {
	if err := h.svc.UnregisterDevice(c.Context(), middleware.UserID(c), c.Params("token")); err != nil {
		return mapErr(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}
