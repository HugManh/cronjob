package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/HugManh/cronjob/internal/model"
	"github.com/HugManh/cronjob/pkg/logger"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

var vietnamTime = time.FixedZone("Asia/Ho_Chi_Minh", 7*60*60)
var telegramTokenPattern = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)
var telegramChatPattern = regexp.MustCompile(`^-?[0-9]+$`)

var ErrSubscriptionSendExpired = errors.New("subscription is on or past its expiry date")
var ErrSubscriptionSendNoDestination = errors.New("subscription has no active Telegram destination")

func SendSubscriptionNow(ctx context.Context, db *gorm.DB, sub model.Subscription, legacyToken, legacyChatID string) error {
	return sendSubscriptionNow(ctx, db, sub, legacyToken, legacyChatID, newTelegramClient())
}

func sendSubscriptionNow(ctx context.Context, db *gorm.DB, sub model.Subscription, legacyToken, legacyChatID string, client *http.Client) error {
	days, midnight := subscriptionReminderWindow(sub, time.Now())
	if days < 1 {
		return ErrSubscriptionSendExpired
	}
	ctx, cancel := context.WithDeadline(ctx, midnight)
	defer cancel()
	token, chatID, err := subscriptionTelegramDestination(db.WithContext(ctx), sub, legacyToken, legacyChatID)
	if err != nil {
		return err
	}
	if !telegramTokenPattern.MatchString(token) || !telegramChatPattern.MatchString(chatID) {
		return ErrSubscriptionSendNoDestination
	}
	return sendTelegram(ctx, client, telegramAPI+token+"/sendMessage", chatID, reminderMessage(sub, days))
}

func subscriptionReminderWindow(sub model.Subscription, now time.Time) (int, time.Time) {
	y, m, d := now.In(vietnamTime).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	expiryYear, expiryMonth, expiryDay := sub.ExpiresOn.Date()
	expiryDate := time.Date(expiryYear, expiryMonth, expiryDay, 0, 0, 0, 0, time.UTC)
	return int((expiryDate.Unix() - today.Unix()) / 86400), time.Date(y, m, d+1, 0, 0, 0, 0, vietnamTime)
}

func subscriptionTelegramDestination(db *gorm.DB, sub model.Subscription, legacyToken, legacyChatID string) (string, string, error) {
	if sub.TelegramBotID == nil {
		return legacyToken, legacyChatID, nil
	}
	if sub.TelegramChatID == nil {
		return "", "", nil
	}
	var bot model.TelegramBot
	query := db.Select("token").Where("id = ? AND active", *sub.TelegramBotID).Find(&bot)
	if query.Error != nil || query.RowsAffected == 0 {
		return "", "", query.Error
	}
	return bot.Token, strconv.FormatInt(*sub.TelegramChatID, 10), nil
}

// CheckTelegramDefaults returns the default destination, or empty values when it is unusable.
func CheckTelegramDefaults(token, chatID string) (string, string) {
	if (token != "" || chatID != "") &&
		(!telegramTokenPattern.MatchString(token) || !telegramChatPattern.MatchString(chatID)) {
		logger.Warnf("web subscription reminders require both TELEGRAM_BOT_TOKEN and numeric TELEGRAM_CHAT_ID")
		return "", ""
	}
	return token, chatID
}

func ScheduleSubscriptionReminders(scheduler *cron.Cron, db *gorm.DB, token, chatID string) error {
	token, chatID = CheckTelegramDefaults(token, chatID)
	job := cron.FuncJob(func() {
		now := time.Now()
		if err := RunSubscriptionSchedules(context.Background(), db, now, token, chatID); err != nil {
			logger.Errorf("additional subscription schedules: %v", err)
		}
	})
	// Check each minute for reminders due at the plan's configured local time.
	_, err := scheduler.AddJob("0 * * * * *",
		cron.SkipIfStillRunning(cron.DefaultLogger)(job))
	return err
}

func sendTelegram(ctx context.Context, client *http.Client, endpoint, chatID, message string) error {
	var result struct {
		MessageID int64 `json:"message_id"`
	}
	if err := telegramRequest(ctx, client, endpoint, map[string]string{"chat_id": chatID, "text": message}, &result); err != nil {
		return err
	}
	if result.MessageID == 0 {
		return fmt.Errorf("Telegram did not confirm delivery")
	}
	return nil
}

func reminderMessage(sub model.Subscription, days int) string {
	status := "dự kiến, cần xác nhận"
	if sub.Confirmed {
		status = "đã xác nhận"
	}
	lines := []string{
		"🔔 Nhắc hạn gói AI",
		sub.Name,
		fmt.Sprintf("Ngày hết hạn hoặc gia hạn: %s (%s)", sub.ExpiresOn.Format("02/01/2006"), status),
		fmt.Sprintf("Còn %d ngày · %d suất", days, sub.Seats),
	}
	if sub.Note != "" {
		lines = append(lines, "Ghi chú: "+sub.Note)
	}
	return strings.Join(lines, "\n")
}
