// Package server wires modules into a Fiber app (the composition root).
package server

import (
	"context"
	_ "embed"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/aulansah/rapim-api/internal/attendance"
	"github.com/aulansah/rapim-api/internal/auth"
	"github.com/aulansah/rapim-api/internal/config"
	"github.com/aulansah/rapim-api/internal/event"
	"github.com/aulansah/rapim-api/internal/middleware"
	"github.com/aulansah/rapim-api/internal/notification"
	"github.com/aulansah/rapim-api/internal/platform/cache"
	"github.com/aulansah/rapim-api/internal/platform/httpx"
	"github.com/aulansah/rapim-api/internal/platform/token"
	"github.com/aulansah/rapim-api/internal/qa"
	"github.com/aulansah/rapim-api/internal/user"
)

//go:embed docs.html
var docsHTML []byte

//go:embed openapi.json
var openAPISpec []byte

//go:embed swagger.html
var swaggerHTML []byte

type Deps struct {
	Cfg   config.Config
	Log   *zap.Logger
	DB    *gorm.DB
	Cache cache.Cache
	// AuthRatePerMinute limits /auth/* per IP. Zero means 20.
	AuthRatePerMinute int
}

func New(d Deps) *fiber.App {
	if d.AuthRatePerMinute == 0 {
		d.AuthRatePerMinute = 20
	}
	app := fiber.New(fiber.Config{
		AppName:      "rapim-api",
		ErrorHandler: httpx.ErrorHandler(d.Log),
		BodyLimit:    1 << 20,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
		// Behind a reverse proxy (Render, nginx) the TCP peer is the proxy, so the
		// client IP comes from ProxyHeader. Only set it when a proxy you control
		// overwrites that header; otherwise clients could spoof their IP.
		ProxyHeader:           d.Cfg.ProxyHeader,
		EnableIPValidation:    true,
		DisableStartupMessage: d.Cfg.IsProduction(),
	})
	app.Use(recover.New())
	app.Use(cors.New(cors.Config{
		AllowOrigins: d.Cfg.CORSOrigins,
		AllowHeaders: "Origin, Content-Type, Accept, Authorization",
		AllowMethods: "GET,POST,PUT,PATCH,DELETE,OPTIONS",
	}))
	app.Use(middleware.RequestLog(d.Log))

	// ---- wiring: repository -> service -> handler ----
	tokens := token.NewManager(d.Cfg.JWTSecret, d.Cfg.AccessTTL)

	userRepo := user.NewRepository(d.DB)
	userSvc := user.NewService(userRepo)
	authSvc := auth.NewService(userRepo, tokens, auth.NewTokenStore(d.DB), d.Cfg.RefreshTTL)
	eventSvc := event.NewService(event.NewRepository(d.DB), d.Cache)
	qaSvc := qa.NewService(qa.NewRepository(d.DB))
	attSvc := attendance.NewService(attendance.NewRepository(d.DB), userRepo, d.Cfg.Venue, d.Cfg.GeofenceEnabled)
	notifSvc := notification.NewService(notification.NewRepository(d.DB), notification.LogPusher{Log: d.Log})

	// ---- routes ----
	app.Get("/", func(c *fiber.Ctx) error { return c.Redirect("/docs", fiber.StatusFound) })
	app.Get("/docs", func(c *fiber.Ctx) error {
		c.Set("Cache-Control", "no-cache")
		c.Type("html", "utf-8")
		return c.Send(docsHTML)
	})

	app.Get("/openapi.json", func(c *fiber.Ctx) error {
		c.Set("Cache-Control", "no-cache")
		c.Type("json", "utf-8")
		return c.Send(openAPISpec)
	})
	app.Get("/swagger", func(c *fiber.Ctx) error {
		c.Type("html", "utf-8")
		return c.Send(swaggerHTML)
	})

	api := app.Group("/api")
	api.Get("/health", func(c *fiber.Ctx) error {
		ctx, cancel := context.WithTimeout(c.Context(), 2*time.Second)
		defer cancel()
		sqlDB, err := d.DB.DB()
		if err == nil {
			err = sqlDB.PingContext(ctx)
		}
		if err != nil {
			return httpx.New(fiber.StatusServiceUnavailable, "unhealthy", "database unreachable")
		}
		return c.JSON(fiber.Map{"status": "ok", "time": time.Now().UTC()})
	})
	auth.NewHandler(authSvc).Routes(api, d.AuthRatePerMinute)

	secured := api.Group("", middleware.Auth(tokens))
	user.NewHandler(userSvc).Routes(secured)
	event.NewHandler(eventSvc).Routes(secured)
	qa.NewHandler(qaSvc).Routes(secured)
	attendance.NewHandler(attSvc).Routes(secured)
	notification.NewHandler(notifSvc).Routes(secured)

	// Unknown routes get the same JSON error shape instead of plain text.
	app.Use(func(c *fiber.Ctx) error { return httpx.NotFound("route not found") })
	return app
}
