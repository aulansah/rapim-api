package qa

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
	r.Get("/askboe", h.list(KindAskBoe))
	r.Post("/askboe", h.ask)
	r.Post("/askboe/:id/upvote", h.upvote)
	r.Delete("/askboe/:id/upvote", h.unvote)
	r.Put("/askboe/:id/answer", middleware.RequireRole("admin"), h.answer)
	r.Get("/help", h.list(KindHelp))
}

func mapErr(err error) error {
	if errors.Is(err, ErrNotFound) {
		return httpx.NotFound("question not found")
	}
	return err
}

func (h *Handler) list(kind string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		v, err := h.svc.List(c.Context(), kind, middleware.UserID(c))
		if err != nil {
			return err
		}
		return c.JSON(v)
	}
}

func (h *Handler) ask(c *fiber.Ctx) error {
	var in AskInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	v, err := h.svc.Ask(c.Context(), middleware.UserID(c), in)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(v)
}

func (h *Handler) upvote(c *fiber.Ctx) error {
	id, err := middleware.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	v, err := h.svc.Upvote(c.Context(), id, middleware.UserID(c))
	if err != nil {
		return mapErr(err)
	}
	return c.JSON(v)
}

func (h *Handler) unvote(c *fiber.Ctx) error {
	id, err := middleware.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	v, err := h.svc.Unvote(c.Context(), id, middleware.UserID(c))
	if err != nil {
		return mapErr(err)
	}
	return c.JSON(v)
}

func (h *Handler) answer(c *fiber.Ctx) error {
	id, err := middleware.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in AnswerInput
	if err := validation.Bind(c, &in); err != nil {
		return err
	}
	v, err := h.svc.Answer(c.Context(), id, in)
	if err != nil {
		return mapErr(err)
	}
	return c.JSON(v)
}
