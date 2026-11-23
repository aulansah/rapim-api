package attendance

import (
	"errors"
	"strconv"

	"github.com/gofiber/fiber/v2"

	"github.com/aulansah/rapim-api/internal/middleware"
	"github.com/aulansah/rapim-api/internal/platform/httpx"
	"github.com/aulansah/rapim-api/internal/platform/validation"
	"github.com/aulansah/rapim-api/internal/user"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Routes(r fiber.Router) {
	r.Get("/presence", h.presence)
	r.Post("/presence/checkin", h.checkIn)
	r.Get("/attendance", h.list)
	r.Get("/location", func(c *fiber.Ctx) error { return c.JSON(h.svc.Location()) })
	r.Get("/location/distance", h.distance)
}

func (h *Handler) presence(c *fiber.Ctx) error {
	p, err := h.svc.Presence(c.Context(), middleware.UserID(c))
	if errors.Is(err, user.ErrNotFound) {
		return httpx.Unauthorized("user no longer exists")
	}
	if err != nil {
		return err
	}
	return c.JSON(p)
}

func (h *Handler) list(c *fiber.Ctx) error {
	v, err := h.svc.List(c.Context(), middleware.UserID(c))
	if err != nil {
		return err
	}
	return c.JSON(v)
}

// checkIn: a rejected check-in is an expected outcome, so it is HTTP 200 with
// success=false and a machine-readable code (the app switches on the code).
func (h *Handler) checkIn(c *fiber.Ctx) error {
	var in CheckInInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	res, err := h.svc.CheckIn(c.Context(), middleware.UserID(c), in)
	if err != nil {
		return err
	}
	return c.JSON(res)
}

func (h *Handler) distance(c *fiber.Ctx) error {
	lat, err1 := strconv.ParseFloat(c.Query("lat"), 64)
	lng, err2 := strconv.ParseFloat(c.Query("lng"), 64)
	if err1 != nil || err2 != nil {
		return httpx.BadRequest("lat and lng query parameters are required numbers")
	}
	d, err := h.svc.Distance(lat, lng)
	if err != nil {
		return httpx.BadRequest("lat/lng out of range")
	}
	return c.JSON(d)
}
