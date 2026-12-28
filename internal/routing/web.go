package routing

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/HugManh/cronjob/internal/service"
	view "github.com/HugManh/cronjob/internal/web"
	templates "github.com/HugManh/cronjob/views"
)

func registerWebRoutes(router *gin.Engine, db *gorm.DB, tm *service.TaskManager, webhooks *service.TelegramWebhooks) {
	router.GET("/", view.Home)
	router.StaticFileFS("/favicon.png", "branding/dino.png", http.FS(templates.Files))
	view.RegisterRoutes(router.Group("/view"), db, tm, webhooks)
}
