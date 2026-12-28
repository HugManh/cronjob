package routing

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/HugManh/cronjob/internal/service"
	view "github.com/HugManh/cronjob/internal/web"
)

func registerWebRoutes(router *gin.Engine, db *gorm.DB, tm *service.TaskManager) {
	router.GET("/", view.Home)
	router.StaticFile("/favicon.png", "./views/branding/dino.png")
	view.RegisterRoutes(router.Group("/view"), db, tm)
}
