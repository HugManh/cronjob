package routing

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/HugManh/cronjob/internal/service"
	view "github.com/HugManh/cronjob/internal/web"
)

type ServerData struct {
	DB          *gorm.DB
	Router      *gin.Engine
	TaskManager *service.TaskManager
	// Auth is nil when no login is configured.
	Auth *view.Auth
	// Webhooks is nil when bots are polled.
	Webhooks *service.TelegramWebhooks
	// CronSecret and RunDueJobs are set when an outside scheduler starts jobs.
	CronSecret string
	RunDueJobs func(context.Context, time.Time) error
	// ServiceName and Version identify the application to health monitors.
	ServiceName, Version string
}

func registerRoutes(server *ServerData) error {
	if server.Auth != nil {
		server.Auth.RegisterRoutes(server.Router, server.DB)
	}
	var lastRun func(context.Context) (time.Time, error)
	if server.RunDueJobs != nil {
		lastRun = server.TaskManager.LastRun
	}
	view.RegisterHealth(server.Router, server.DB, server.ServiceName, server.Version, lastRun)
	if server.RunDueJobs != nil {
		view.RegisterCron(server.Router, server.CronSecret, server.RunDueJobs)
	}
	if server.Webhooks != nil {
		view.RegisterTelegramWebhook(server.Router, server.DB, server.Webhooks)
	}
	registerWebRoutes(server.Router, server.DB, server.TaskManager, server.Webhooks)
	registerAPIRoutes(server.Router.Group("/api/v1"), server.DB, server.TaskManager)
	registerErrorHandlers(server.Router)
	return nil
}

func registerErrorHandlers(router *gin.Engine) {
	router.NoRoute(func(c *gin.Context) {
		c.JSON(404, gin.H{
			"error": "Route not found",
			"path":  c.Request.URL.Path,
		})
	})

	router.NoMethod(func(c *gin.Context) {
		c.JSON(405, gin.H{
			"error":  "Method not allowed",
			"method": c.Request.Method,
			"path":   c.Request.URL.Path,
		})
	})
}
