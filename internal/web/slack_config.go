package view

import (
	"net/http"
	"strings"

	"github.com/CloudyKit/jet/v6"
	slackdto "github.com/HugManh/cronjob/internal/dto/slack"
	"github.com/HugManh/cronjob/internal/repository"
	"github.com/HugManh/cronjob/internal/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func registerSlackConfigForm(group *gin.RouterGroup, db *gorm.DB) {
	form := func(c *gin.Context) {
		var input slackdto.CreateSlackRequest
		render := func(status int, message string) {
			vars := make(jet.VarMap)
			vars.Set("Title", "Kết nối Slack")
			vars.Set("Channel", input.ChatID)
			vars.Set("Error", message)
			renderPage(c, "slacks/config_form", status, vars)
		}
		if c.Request.Method == http.MethodGet {
			render(http.StatusOK, "")
			return
		}
		if !parseWebForm(c) {
			return
		}
		input.BotToken = strings.TrimSpace(c.Request.PostForm.Get("token"))
		input.ChatID = strings.TrimSpace(c.Request.PostForm.Get("channel"))
		if input.Validate() != nil || len(input.BotToken) > 255 || len(input.ChatID) > 255 ||
			strings.ContainsAny(input.BotToken+input.ChatID, "\x00\r\n") {
			render(http.StatusUnprocessableEntity, "Kiểm tra bot token và Channel ID.")
			return
		}
		privateDB := db.WithContext(c.Request.Context()).Session(&gorm.Session{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
		slack := service.NewSlackService(repository.NewSlackRepository(privateDB))
		if err := slack.CreateSlack(input); err != nil {
			render(http.StatusInternalServerError, "Không thể lưu cấu hình Slack.")
			return
		}
		c.Redirect(http.StatusSeeOther, "/view/slacks/")
	}
	group.GET("/new", form)
	group.POST("/new", form)
}
