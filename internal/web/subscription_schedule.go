package view

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/CloudyKit/jet/v6"
	"github.com/HugManh/cronjob/configs"
	"github.com/HugManh/cronjob/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type scheduleBotChoice struct {
	ID       int64
	Name     string
	Username string
	Active   bool
	Chat     string
	Missing  bool
}

type scheduleEditor struct {
	model.SubscriptionSchedule
	Action     string
	Options    []scheduleBotChoice
	Recipients []scheduleBotChoice
	Editing    bool
	Error      string
}

func scheduleOptions(db *gorm.DB) ([]scheduleBotChoice, error) {
	var bots []scheduleBotChoice
	if err := db.Model(&model.TelegramBot{}).Select("id", "name", "username", "active").Order("active DESC, name").Scan(&bots).Error; err != nil {
		return nil, err
	}
	cfg := configs.Load()
	if cfg.TelegramBotToken != "" && cfg.TelegramChatID != "" {
		bots = append(bots, scheduleBotChoice{Name: "Telegram từ cấu hình ứng dụng", Chat: cfg.TelegramChatID, Active: true})
	}
	var slacks []struct {
		ID     int64
		ChatID string
	}
	if err := db.Model(&model.Slack{}).Select("id", "chat_id").Order("id").Scan(&slacks).Error; err != nil {
		return nil, err
	}
	for _, slack := range slacks {
		bots = append(bots, scheduleBotChoice{ID: -slack.ID, Name: "Slack · " + slack.ChatID, Active: true})
	}
	return bots, nil
}

func scheduleRecipients(targets []model.SubscriptionScheduleTarget, options []scheduleBotChoice) []scheduleBotChoice {
	recipients := make([]scheduleBotChoice, 0, len(targets))
	for _, target := range targets {
		choice := scheduleBotChoice{ID: target.BotID, Name: "Cấu hình đã gỡ", Missing: true}
		if i := slices.IndexFunc(options, func(o scheduleBotChoice) bool { return o.ID == target.BotID }); i >= 0 {
			choice = options[i]
		}
		if choice.ID > 0 {
			choice.Chat = strconv.FormatInt(target.ChatID, 10)
		}
		recipients = append(recipients, choice)
	}
	return recipients
}

func loadSubscription(c *gin.Context, db *gorm.DB) (model.Subscription, bool) {
	var plan model.Subscription
	id, err := strconv.ParseUint(c.Param("id"), 10, 63)
	if err != nil || id == 0 {
		c.String(http.StatusNotFound, "Không tìm thấy gói.")
		return plan, false
	}
	result := db.WithContext(c.Request.Context()).Find(&plan, id)
	if result.Error != nil {
		subscriptionError(c, result.Error)
		return plan, false
	}
	if result.RowsAffected == 0 {
		c.String(http.StatusNotFound, "Không tìm thấy gói.")
		return plan, false
	}
	return plan, true
}

func registerSubscriptionSchedules(group *gin.RouterGroup, db *gorm.DB) {
	renderSchedules := func(c *gin.Context, plan model.Subscription, current *scheduleEditor, status int) {
		db := db.WithContext(c.Request.Context())
		var schedules []model.SubscriptionSchedule
		if err := db.Where("subscription_id = ?", plan.ID).Order("id").Find(&schedules).Error; err != nil {
			subscriptionError(c, err)
			return
		}
		options, err := scheduleOptions(db)
		if err != nil {
			subscriptionError(c, err)
			return
		}
		var targets []model.SubscriptionScheduleTarget
		if err := db.Where("schedule_id IN (?)", db.Model(&model.SubscriptionSchedule{}).
			Select("id").Where("subscription_id = ?", plan.ID)).Order("bot_id").Find(&targets).Error; err != nil {
			subscriptionError(c, err)
			return
		}
		bySchedule := make(map[uint64][]model.SubscriptionScheduleTarget)
		for _, target := range targets {
			bySchedule[target.ScheduleID] = append(bySchedule[target.ScheduleID], target)
		}
		editors := make([]scheduleEditor, 0, len(schedules))
		for _, schedule := range schedules {
			if current != nil && current.ID == schedule.ID {
				editors = append(editors, *current)
				continue
			}
			editors = append(editors, scheduleEditor{SubscriptionSchedule: schedule, Options: options,
				Action:     fmt.Sprintf("%s%d/schedules/%d", subscriptionsURL, plan.ID, schedule.ID),
				Recipients: scheduleRecipients(bySchedule[schedule.ID], options)})
		}
		vars := make(jet.VarMap)
		vars.Set("Title", "Lịch nhắc")
		vars.Set("Plan", plan)
		vars.Set("Schedules", editors)
		if current != nil && current.ID == 0 {
			vars.Set("NewSchedule", *current)
		}
		renderPage(c, "subscriptions/schedules", status, vars)
	}
	group.GET("/:id/schedules", func(c *gin.Context) {
		plan, ok := loadSubscription(c, db)
		if !ok {
			return
		}
		renderSchedules(c, plan, nil, http.StatusOK)
	})

	form := func(c *gin.Context) {
		plan, ok := loadSubscription(c, db)
		if !ok {
			return
		}
		db := db.WithContext(c.Request.Context())
		base := fmt.Sprintf("%s%d/schedules", subscriptionsURL, plan.ID)
		action := base + "/new"
		schedule := model.SubscriptionSchedule{SubscriptionID: plan.ID, Clock: model.DefaultReminderTime, LeadDays: model.DefaultReminderLeadDays, Active: true}
		if raw := c.Param("schedule"); raw != "" {
			id, err := strconv.ParseUint(raw, 10, 63)
			if err != nil || id == 0 {
				c.String(http.StatusNotFound, "Không tìm thấy lịch.")
				return
			}
			if c.Request.Method == http.MethodGet {
				c.Redirect(http.StatusFound, fmt.Sprintf("%s#lich-nhac-%d", base, id))
				return
			}
			result := db.Where("id = ? AND subscription_id = ?", id, plan.ID).Find(&schedule)
			if result.Error != nil {
				subscriptionError(c, result.Error)
				return
			}
			if result.RowsAffected == 0 {
				c.String(http.StatusNotFound, "Không tìm thấy lịch.")
				return
			}
			action = fmt.Sprintf("%s/%d", base, id)
		}
		options, err := scheduleOptions(db)
		if err != nil {
			subscriptionError(c, err)
			return
		}
		var stored []model.SubscriptionScheduleTarget
		if schedule.ID != 0 {
			if err := db.Where("schedule_id = ?", schedule.ID).Order("bot_id").Find(&stored).Error; err != nil {
				subscriptionError(c, err)
				return
			}
		}
		recipients := scheduleRecipients(stored, options)
		render := func(status int, message string) {
			renderSchedules(c, plan, &scheduleEditor{SubscriptionSchedule: schedule, Options: options,
				Recipients: recipients, Action: action, Editing: true, Error: message}, status)
		}
		if c.Request.Method == http.MethodGet {
			render(http.StatusOK, "")
			return
		}
		if !parseWebForm(c) {
			return
		}
		input := c.Request.PostForm
		schedule.Name = strings.TrimSpace(input.Get("name"))
		clock, clockErr := model.ParseReminderTime(input.Get("clock"))
		days, daysErr := strconv.ParseInt(input.Get("lead_days"), 10, 32)
		repeat := input.Get("repeat")
		schedule.Clock, schedule.LeadDays, schedule.RepeatDaily, schedule.Active = clock, int(days), repeat == "daily", input.Get("active") == "1"
		var targets []model.SubscriptionScheduleTarget
		badChat := false
		ids, chats := input["recipient_id"], input["recipient_chat"]
		seen := make(map[int64]bool, len(ids))
		recipients = nil
		for i, value := range ids {
			id, err := strconv.ParseInt(value, 10, 64)
			if err != nil || seen[id] || i >= len(chats) {
				badChat = true
				continue
			}
			seen[id] = true
			option := slices.IndexFunc(options, func(o scheduleBotChoice) bool { return o.ID == id })
			previous := slices.IndexFunc(stored, func(t model.SubscriptionScheduleTarget) bool { return t.BotID == id })
			if option < 0 && previous < 0 {
				badChat = true
				continue
			}
			choice := scheduleBotChoice{ID: id, Name: "Cấu hình đã gỡ", Missing: true}
			if option >= 0 {
				choice = options[option]
			}
			choice.Chat = strings.TrimSpace(chats[i])
			recipients = append(recipients, choice)
			var chat int64
			if id > 0 {
				chat, err = strconv.ParseInt(choice.Chat, 10, 64)
				if err != nil || chat == 0 {
					badChat = true
					continue
				}
			}
			targets = append(targets, model.SubscriptionScheduleTarget{BotID: id, ChatID: chat})
		}
		if schedule.Name == "" || utf8.RuneCountInString(schedule.Name) > 100 || strings.ContainsRune(schedule.Name, 0) ||
			clockErr != nil || daysErr != nil || days < 1 || (repeat != "once" && repeat != "daily") {
			render(http.StatusUnprocessableEntity, "Kiểm tra tên, giờ nhắc, tần suất và số ngày báo trước. Mốc nhắc phải trước ít nhất 1 ngày.")
			return
		}
		if badChat || len(targets) == 0 {
			render(http.StatusUnprocessableEntity, "Chọn ít nhất một nơi nhận, không chọn trùng và nhập Chat ID cho từng bot Telegram.")
			return
		}
		err = db.Transaction(func(tx *gorm.DB) error {
			if schedule.ID == 0 {
				if err := tx.Create(&schedule).Error; err != nil {
					return err
				}
			} else {
				result := tx.Model(&schedule).Where("subscription_id = ?", plan.ID).
					Select("Name", "Clock", "LeadDays", "RepeatDaily", "Active").Updates(schedule)
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected == 0 {
					return gorm.ErrRecordNotFound
				}
			}
			if err := tx.Where("schedule_id = ?", schedule.ID).Delete(&model.SubscriptionScheduleTarget{}).Error; err != nil {
				return err
			}
			for i := range targets {
				targets[i].ScheduleID = schedule.ID
			}
			return tx.Create(&targets).Error
		})
		if err != nil {
			subscriptionError(c, err)
			return
		}
		c.Redirect(http.StatusSeeOther, base)
	}
	group.GET("/:id/schedules/new", form)
	group.POST("/:id/schedules/new", form)
	group.GET("/:id/schedules/:schedule", form)
	group.POST("/:id/schedules/:schedule", form)
}
