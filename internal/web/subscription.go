package view

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CloudyKit/jet/v6"
	"github.com/HugManh/cronjob/configs"
	"github.com/HugManh/cronjob/internal/model"
	"github.com/HugManh/cronjob/internal/service"
	"github.com/HugManh/cronjob/pkg/logger"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const subscriptionsURL = "/view/subscriptions/"

type subscriptionListEntry struct {
	model.Subscription
	ActiveSchedules int
}

func registerSubscriptions(rg *gin.RouterGroup, db *gorm.DB) {
	subscriptions := rg.Group("/subscriptions")
	registerSubscriptionSchedules(subscriptions, db)
	subscriptions.GET("/", func(c *gin.Context) {
		var plans []subscriptionListEntry
		if err := db.WithContext(c.Request.Context()).Raw(`
			SELECT plan.*, (SELECT count(*) FROM subscription_schedules WHERE subscription_id = plan.id AND active) AS active_schedules
			FROM subscriptions AS plan ORDER BY expires_on, id
		`).Scan(&plans).Error; err != nil {
			subscriptionError(c, err)
			return
		}
		var history []struct {
			model.SubscriptionReminder
			Name string
		}
		if err := db.WithContext(c.Request.Context()).Raw(`
			SELECT reminder.subscription_id, reminder.expires_on, reminder.days_before, reminder.sent_at, plan.name
			FROM subscription_reminders AS reminder JOIN subscriptions AS plan ON plan.id = reminder.subscription_id
			UNION
			SELECT schedule.subscription_id, delivery.expires_on, delivery.days_before, delivery.sent_at, plan.name
			FROM subscription_schedule_deliveries AS delivery
			JOIN subscription_schedules AS schedule ON schedule.id = delivery.schedule_id
			JOIN subscriptions AS plan ON plan.id = schedule.subscription_id
			ORDER BY sent_at DESC LIMIT 30
		`).Scan(&history).Error; err != nil {
			subscriptionError(c, err)
			return
		}
		for index := range history {
			history[index].SentAt = history[index].SentAt.In(time.FixedZone("ICT", 7*60*60))
		}
		vars := make(jet.VarMap)
		vars.Set("Title", "Gói AI")
		vars.Set("Plans", plans)
		vars.Set("History", history)
		vars.Set("SendStatus", c.Query("send"))
		renderSubscriptionPage(c, "subscriptions/list", http.StatusOK, vars)
	})

	subscriptions.POST("/:id/send", func(c *gin.Context) {
		if !parseWebForm(c) {
			return
		}
		plan, ok := loadSubscription(c, db)
		if !ok {
			return
		}
		cfg := configs.Load()
		destinations, err := subscriptionSendChoices(db.WithContext(c.Request.Context()), plan, cfg.TelegramBotToken, cfg.TelegramChatID)
		if err != nil {
			subscriptionError(c, err)
			return
		}
		keys := c.Request.PostForm["recipient"]
		if len(destinations) > 1 && len(keys) == 0 {
			vars := make(jet.VarMap)
			vars.Set("Title", "Chọn nơi nhận")
			vars.Set("Plan", plan)
			vars.Set("Choices", destinations)
			renderPage(c, "subscriptions/send", http.StatusOK, vars)
			return
		}
		if len(destinations) == 0 {
			c.Redirect(http.StatusSeeOther, subscriptionsURL+"?send=no-destination")
			return
		}
		if len(keys) == 0 {
			keys = []string{destinations[0].Key}
		}
		chosen := make(map[string]bool, len(keys))
		for _, key := range keys {
			chosen[key] = true
		}
		pending := make([]subscriptionSendChoice, 0, len(chosen))
		for _, choice := range destinations {
			if chosen[choice.Key] {
				pending = append(pending, choice)
			}
		}
		if len(pending) != len(chosen) {
			c.Redirect(http.StatusSeeOther, subscriptionsURL+"?send=no-destination")
			return
		}
		status, sent := "sent", 0
		for _, choice := range pending {
			routed := plan
			routed.TelegramBotID, routed.TelegramChatID = nil, nil
			if choice.Key != "default" {
				routed.TelegramBotID, routed.TelegramChatID = &choice.BotID, &choice.ChatID
			}
			var err error
			if choice.BotID < 0 {
				err = service.SendSubscriptionNowToSlack(c.Request.Context(), db, routed, -choice.BotID)
			} else {
				err = service.SendSubscriptionNow(c.Request.Context(), db, routed, cfg.TelegramBotToken, cfg.TelegramChatID)
			}
			switch {
			case err == nil:
				sent++
			case errors.Is(err, service.ErrSubscriptionSendExpired):
				status = "expired"
			case errors.Is(err, service.ErrSubscriptionSendNoDestination):
				status = "no-destination"
			default:
				logger.Warnf("manual subscription reminder %d: %v", plan.ID, err)
				status = "failed"
			}
		}
		if sent != 0 && sent != len(pending) {
			status = "partial"
		}
		c.Redirect(http.StatusSeeOther, subscriptionsURL+"?send="+status)
	})

	form := func(c *gin.Context) {
		var plan model.Subscription
		var expiry string
		var id uint64
		if rawID := c.Param("id"); rawID != "" {
			parsedID, err := strconv.ParseUint(rawID, 10, 63)
			if err != nil || parsedID == 0 {
				c.String(http.StatusNotFound, "Không tìm thấy gói.")
				return
			}
			id = parsedID
		}
		ctxDB := db.WithContext(c.Request.Context())
		action := subscriptionsURL + "new"
		if id != 0 {
			action = subscriptionsURL + strconv.FormatUint(id, 10)
		}
		renderForm := func(status int, message string) {
			vars := make(jet.VarMap)
			vars.Set("Title", "Cài đặt gói AI")
			vars.Set("Plan", plan)
			vars.Set("Expiry", expiry)
			vars.Set("Action", action)
			vars.Set("Error", message)
			renderSubscriptionPage(c, "subscriptions/form", status, vars)
		}
		if c.Request.Method == http.MethodGet {
			if id == 0 {
				plan.Seats = 1
			} else {
				query := ctxDB.Find(&plan, id)
				if query.Error != nil {
					subscriptionError(c, query.Error)
					return
				}
				if query.RowsAffected == 0 {
					c.String(http.StatusNotFound, "Không tìm thấy gói.")
					return
				}
				expiry = plan.ExpiresOn.Format(time.DateOnly)
			}
			renderForm(http.StatusOK, "")
			return
		}

		if !parseWebForm(c) {
			return
		}
		plan.ID = id
		plan.Name = strings.TrimSpace(c.Request.PostForm.Get("name"))
		plan.Note = strings.TrimSpace(c.Request.PostForm.Get("note"))
		plan.Confirmed = c.Request.PostForm.Get("confirmed") == "1"
		expiry = c.Request.PostForm.Get("expires")
		expiresOn, dateErr := time.Parse(time.DateOnly, expiry)
		seats, seatErr := strconv.ParseInt(c.Request.PostForm.Get("seats"), 10, 32)
		plan.Seats = int(seats)
		if plan.Name == "" || utf8.RuneCountInString(plan.Name) > 150 ||
			dateErr != nil || expiresOn.Year() < 1 || seatErr != nil || seats < 1 ||
			utf8.RuneCountInString(plan.Note) > 1000 ||
			strings.ContainsRune(plan.Name+plan.Note, 0) {
			renderForm(http.StatusUnprocessableEntity, "Kiểm tra tên gói, ngày hết hạn, số suất và ghi chú.")
			return
		}
		plan.ExpiresOn = expiresOn
		if id == 0 {
			if err := ctxDB.Create(&plan).Error; err != nil {
				subscriptionError(c, err)
				return
			}
		} else {
			result := ctxDB.Model(&plan).Select("Name", "ExpiresOn", "Seats", "Confirmed", "Note").Updates(plan)
			if result.Error != nil {
				subscriptionError(c, result.Error)
				return
			}
			if result.RowsAffected == 0 {
				c.String(http.StatusNotFound, "Không tìm thấy gói.")
				return
			}
		}
		c.Redirect(http.StatusSeeOther, fmt.Sprintf("%s%d/schedules", subscriptionsURL, plan.ID))
	}
	subscriptions.GET("/new", form)
	subscriptions.POST("/new", form)
	subscriptions.GET("/:id", form)
	subscriptions.POST("/:id", form)
}

type subscriptionSendChoice struct {
	Key    string
	Label  string
	BotID  int64
	ChatID int64
}

func subscriptionSendChoices(db *gorm.DB, plan model.Subscription, token, chatID string) ([]subscriptionSendChoice, error) {
	var choices []subscriptionSendChoice
	var targets []struct {
		BotID    int64
		ChatID   int64
		Username string
	}
	err := db.Table("subscription_schedule_targets AS target").
		Distinct("target.bot_id", "target.chat_id", "COALESCE(bot.username, slack.chat_id, '') AS username").
		Joins("JOIN subscription_schedules AS schedule ON schedule.id = target.schedule_id").
		Joins("LEFT JOIN telegram_bots AS bot ON bot.id = target.bot_id AND bot.active").
		Joins("LEFT JOIN slacks AS slack ON slack.id = -target.bot_id AND slack.deleted_at IS NULL").
		Where("bot.id IS NOT NULL OR slack.id IS NOT NULL OR target.bot_id = 0").
		Where("schedule.subscription_id = ?", plan.ID).Order("username, target.chat_id").Scan(&targets).Error
	if err != nil {
		return nil, err
	}
	for _, target := range targets {
		if target.BotID == 0 {
			if token != "" && chatID != "" {
				choices = append(choices, subscriptionSendChoice{Key: "default", Label: "Telegram từ cấu hình ứng dụng · Chat " + chatID})
			}
			continue
		}
		if target.BotID < 0 {
			choices = append(choices, subscriptionSendChoice{
				Key: fmt.Sprintf("slack:%d", -target.BotID), Label: "Slack · " + target.Username, BotID: target.BotID,
			})
			continue
		}
		choices = append(choices, subscriptionSendChoice{
			Key: fmt.Sprintf("%d:%d", target.BotID, target.ChatID), Label: fmt.Sprintf("@%s · Chat %d", target.Username, target.ChatID),
			BotID: target.BotID, ChatID: target.ChatID,
		})
	}
	return choices, nil
}

func renderSubscriptionPage(c *gin.Context, name string, status int, vars jet.VarMap) {
	tmpl, err := views.GetTemplate(name)
	if err != nil {
		subscriptionError(c, err)
		return
	}
	var buffer bytes.Buffer
	if err := tmpl.Execute(&buffer, vars, nil); err != nil {
		subscriptionError(c, err)
		return
	}
	c.Data(status, "text/html; charset=utf-8", buffer.Bytes())
}

func subscriptionError(c *gin.Context, err error) {
	logger.Errorf("subscription view: %v", err)
	c.String(http.StatusInternalServerError, "Không thể tải hoặc lưu dữ liệu gói.")
}
