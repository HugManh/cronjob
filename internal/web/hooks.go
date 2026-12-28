package view

import (
	"context"
	"crypto/hmac"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/HugManh/cronjob/internal/service"
	"github.com/HugManh/cronjob/pkg/logger"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const hookTimeout = 50 * time.Second

// RegisterCron lets an outside scheduler run the due jobs. It should call about once a minute.
func RegisterCron(router gin.IRoutes, secret string, run func(context.Context, time.Time) error) {
	handler := func(c *gin.Context) {
		if secret == "" || !hmac.Equal([]byte(c.GetHeader("Authorization")), []byte("Bearer "+secret)) {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), hookTimeout)
		defer cancel()
		if err := run(ctx, time.Now()); err != nil {
			logger.Errorf("scheduled run: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"ok": false})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
	router.GET(CronPath, handler)
	router.POST(CronPath, handler)
}

func RegisterTelegramWebhook(router gin.IRoutes, db *gorm.DB, webhooks *service.TelegramWebhooks) {
	router.POST(service.TelegramWebhookPath+":id", func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || !webhooks.Authorized(id, c.GetHeader("X-Telegram-Bot-Api-Secret-Token")) {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				// Asking Telegram to resend an oversized update would block later messages.
				c.Status(http.StatusOK)
				return
			}
			c.AbortWithStatus(http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), hookTimeout)
		defer cancel()
		if err := webhooks.Handle(ctx, db, id, body); err != nil {
			logger.Warnf("Telegram webhook for bot %d: %v", id, err)
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		c.Status(http.StatusOK)
	})
}
