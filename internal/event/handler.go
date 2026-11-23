package event

import (
	"errors"

	"github.com/gofiber/fiber/v2"

	"github.com/aulansah/rapim-api/internal/middleware"
	"github.com/aulansah/rapim-api/internal/platform/httpx"
	"github.com/aulansah/rapim-api/internal/platform/validation"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes: r is behind Auth; admin routes add RequireRole("admin").
func (h *Handler) Routes(r fiber.Router) {
	admin := middleware.RequireRole("admin")

	r.Get("/akhlak", func(c *fiber.Ctx) error { return c.JSON(h.svc.Akhlak()) })

	r.Get("/news", h.listNews)
	r.Get("/news/:id", h.getNews)
	r.Post("/news", admin, h.createNews)
	r.Put("/news/:id", admin, h.updateNews)
	r.Delete("/news/:id", admin, h.deleteNews)

	r.Get("/rundown", h.rundown)
	r.Post("/rundown/days", admin, h.createDay)
	r.Post("/rundown/days/:id/sessions", admin, h.createSession)
	r.Delete("/rundown/sessions/:id", admin, h.deleteSession)

	r.Get("/gallery", h.gallery)
	r.Post("/gallery", admin, h.createGallery)

	r.Get("/feedback", h.feedback)
	r.Get("/content", h.content)
	r.Get("/selfie/frames", h.selfie)
}

func mapErr(err error) error {
	if errors.Is(err, ErrNotFound) {
		return httpx.NotFound("resource not found")
	}
	return err
}

func (h *Handler) listNews(c *fiber.Ctx) error {
	v, err := h.svc.News(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(v)
}

func (h *Handler) getNews(c *fiber.Ctx) error {
	id, err := middleware.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	v, err := h.svc.NewsByID(c.Context(), id)
	if err != nil {
		return mapErr(err)
	}
	return c.JSON(v)
}

func (h *Handler) createNews(c *fiber.Ctx) error {
	var in NewsInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	v, err := h.svc.CreateNews(c.Context(), in)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(v)
}

func (h *Handler) updateNews(c *fiber.Ctx) error {
	id, err := middleware.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in NewsInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	v, err := h.svc.UpdateNews(c.Context(), id, in)
	if err != nil {
		return mapErr(err)
	}
	return c.JSON(v)
}

func (h *Handler) deleteNews(c *fiber.Ctx) error {
	id, err := middleware.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteNews(c.Context(), id); err != nil {
		return mapErr(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) rundown(c *fiber.Ctx) error {
	v, err := h.svc.Rundown(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(v)
}

func (h *Handler) createDay(c *fiber.Ctx) error {
	var in DayInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	v, err := h.svc.CreateDay(c.Context(), in)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(v)
}

func (h *Handler) createSession(c *fiber.Ctx) error {
	id, err := middleware.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in SessionInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	v, err := h.svc.CreateSession(c.Context(), id, in)
	if err != nil {
		return mapErr(err)
	}
	return c.Status(fiber.StatusCreated).JSON(v)
}

func (h *Handler) deleteSession(c *fiber.Ctx) error {
	id, err := middleware.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteSession(c.Context(), id); err != nil {
		return mapErr(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) gallery(c *fiber.Ctx) error {
	v, err := h.svc.Gallery(c.Context(), c.Query("day"))
	if err != nil {
		return err
	}
	return c.JSON(v)
}

func (h *Handler) createGallery(c *fiber.Ctx) error {
	var in GalleryInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	v, err := h.svc.CreateGallery(c.Context(), in)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(v)
}

func (h *Handler) feedback(c *fiber.Ctx) error {
	v, err := h.svc.Feedback(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(v)
}

func (h *Handler) content(c *fiber.Ctx) error {
	v, err := h.svc.Content(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(v)
}

func (h *Handler) selfie(c *fiber.Ctx) error {
	v, err := h.svc.SelfieFrames(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(v)
}
