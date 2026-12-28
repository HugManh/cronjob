package view

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CloudyKit/jet/v6"
	"github.com/HugManh/cronjob/internal/model"
	"github.com/HugManh/cronjob/internal/service"
	"github.com/HugManh/cronjob/pkg/logger"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	gormlogger "gorm.io/gorm/logger"
)

const telegramBotsURL = "/view/telegram-bots/"

func registerTelegramBots(rg *gin.RouterGroup, db *gorm.DB, webhooks *service.TelegramWebhooks) {
	bots := rg.Group("/telegram-bots")
	bots.GET("/", func(c *gin.Context) {
		var entries []model.TelegramBot
		err := db.WithContext(c.Request.Context()).Select("id", "name", "username", "active").
			Order("name, id").Find(&entries).Error
		if err != nil {
			telegramBotPageError(c, err)
			return
		}
		vars := make(jet.VarMap)
		vars.Set("Title", "Bot Telegram")
		vars.Set("Bots", entries)
		renderPage(c, "telegram_bots/list", http.StatusOK, vars)
	})

	form := func(c *gin.Context) {
		bot := model.TelegramBot{Welcome: "Xin chào! Cảm ơn bạn đã bắt đầu trò chuyện.", Active: true}
		ctxDB := db.WithContext(c.Request.Context())
		action := telegramBotsURL + "new"
		if rawID := c.Param("id"); rawID != "" {
			id, ok := telegramBotID(c)
			if !ok {
				return
			}
			result := ctxDB.Select("id", "name", "username", "welcome", "active").Find(&bot, id)
			if !telegramBotFound(c, result) {
				return
			}
			action = telegramBotsURL + strconv.FormatInt(id, 10)
		}
		renderForm := func(status int, message string) {
			vars := make(jet.VarMap)
			vars.Set("Title", "Cài đặt bot Telegram")
			vars.Set("Bot", bot)
			vars.Set("Action", action)
			vars.Set("Error", message)
			renderPage(c, "telegram_bots/form", status, vars)
		}
		if c.Request.Method == http.MethodGet {
			renderForm(http.StatusOK, "")
			return
		}
		if !parseWebForm(c) {
			return
		}

		bot.Name = strings.TrimSpace(c.Request.PostForm.Get("name"))
		bot.Welcome = strings.TrimSpace(c.Request.PostForm.Get("welcome"))
		bot.Active = c.Request.PostForm.Get("active") == "1"
		token := strings.TrimSpace(c.Request.PostForm.Get("token"))
		if bot.Name == "" || utf8.RuneCountInString(bot.Name) > 150 ||
			bot.Welcome == "" || utf8.RuneCountInString(bot.Welcome) > 1000 ||
			strings.ContainsRune(bot.Name+bot.Welcome, 0) {
			renderForm(http.StatusUnprocessableEntity, "Kiểm tra tên bot và lời chào.")
			return
		}
		verifiedID := bot.ID
		if token != "" || bot.ID == 0 {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
			defer cancel()
			id, username, err := service.VerifyTelegramBot(ctx, token, webhooks)
			if err != nil {
				renderForm(http.StatusUnprocessableEntity, err.Error())
				return
			}
			if bot.ID != 0 && bot.ID != id {
				renderForm(http.StatusUnprocessableEntity, "Token mới phải thuộc cùng bot.")
				return
			}
			verifiedID = id
			bot.Username = username
		}

		// SQL for writes that include a bot token must never appear in logs.
		ctxDB = ctxDB.Session(&gorm.Session{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
		if bot.ID == 0 {
			entry := bot
			entry.ID, entry.Token = verifiedID, token
			result := ctxDB.Clauses(clause.OnConflict{DoNothing: true}).Create(&entry)
			if result.Error != nil {
				telegramBotPageError(c, result.Error)
				return
			}
			if result.RowsAffected == 0 {
				renderForm(http.StatusConflict, "Bot này đã được kết nối.")
				return
			}
		} else {
			fields := map[string]any{"name": bot.Name, "welcome": bot.Welcome, "active": bot.Active}
			if token != "" {
				fields["token"], fields["username"] = token, bot.Username
			}
			result := ctxDB.Model(&bot).Updates(fields)
			if !telegramBotFound(c, result) {
				return
			}
		}
		if err := webhooks.ApplyByID(c.Request.Context(), db, verifiedID); err != nil {
			logger.Warnf("apply webhook of Telegram bot %d: %v", verifiedID, err)
			// The bot is saved, so saving again must update it.
			bot.ID, action = verifiedID, telegramBotsURL+strconv.FormatInt(verifiedID, 10)
			renderForm(http.StatusBadGateway, "Đã lưu bot nhưng chưa kết nối được với Telegram. Bấm Lưu bot để thử lại.")
			return
		}
		c.Redirect(http.StatusSeeOther, telegramBotsURL)
	}
	bots.GET("/new", form)
	bots.POST("/new", form)
	bots.GET("/:id", form)
	bots.POST("/:id", form)
	bots.POST("/:id/remove", func(c *gin.Context) {
		id, ok := telegramBotID(c)
		if !ok || !parseWebForm(c) {
			return
		}
		var bot model.TelegramBot
		ctxDB := db.WithContext(c.Request.Context())
		if !telegramBotFound(c, ctxDB.Select("id", "token").Find(&bot, id)) {
			return
		}
		if !telegramBotFound(c, ctxDB.Delete(&model.TelegramBot{}, id)) {
			return
		}
		if err := webhooks.Remove(c.Request.Context(), bot.Token); err != nil {
			logger.Warnf("remove webhook of Telegram bot %d: %v", id, err)
		}
		c.Redirect(http.StatusSeeOther, telegramBotsURL)
	})
}

func telegramBotID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.String(http.StatusNotFound, "Không tìm thấy bot.")
		return 0, false
	}
	return id, true
}

func telegramBotFound(c *gin.Context, result *gorm.DB) bool {
	if result.Error != nil {
		telegramBotPageError(c, result.Error)
		return false
	}
	if result.RowsAffected == 0 {
		c.String(http.StatusNotFound, "Không tìm thấy bot.")
		return false
	}
	return true
}

func telegramBotPageError(c *gin.Context, err error) {
	// Some database errors can contain values from the failed query.
	logger.Errorf("Telegram bot database error (%T)", err)
	c.String(http.StatusInternalServerError, "Không thể tải hoặc lưu bot.")
}
