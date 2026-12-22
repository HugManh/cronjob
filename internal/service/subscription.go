package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/HugManh/cronjob/internal/model"
	"github.com/HugManh/cronjob/pkg/logger"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var vietnamTime = time.FixedZone("Asia/Ho_Chi_Minh", 7*60*60)
var reminderDays = [...]int{7, 3, 2, 1}
var telegramTokenPattern = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)
var telegramChatPattern = regexp.MustCompile(`^-?[0-9]+$`)

func ScheduleSubscriptionReminders(scheduler *cron.Cron, db *gorm.DB, token, chatID string) error {
	if token == "" && chatID == "" {
		return nil
	}
	if !telegramTokenPattern.MatchString(token) || !telegramChatPattern.MatchString(chatID) {
		return fmt.Errorf("configure both TELEGRAM_BOT_TOKEN and numeric TELEGRAM_CHAT_ID")
	}

	// A redirect must not send the message to a different endpoint.
	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	send := func(ctx context.Context, message string) error {
		return sendTelegram(ctx, client, "https://api.telegram.org/bot"+token+"/sendMessage", chatID, message)
	}
	job := cron.FuncJob(func() {
		if err := runSubscriptionReminders(db, time.Now(), send); err != nil {
			logger.Errorf("subscription reminders: %v", err)
		}
	})
	// The first scan is at 08:00 and later scans retry unfinished reminders that day.
	_, err := scheduler.AddJob("CRON_TZ=Asia/Ho_Chi_Minh 0 */5 8-23 * * *",
		cron.SkipIfStillRunning(cron.DefaultLogger)(job))
	return err
}

func sendTelegram(ctx context.Context, client *http.Client, endpoint, chatID, message string) error {
	payload, err := json.Marshal(map[string]string{"chat_id": chatID, "text": message})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("cannot create Telegram request")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("Telegram request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Telegram returned HTTP %d", res.StatusCode)
	}
	var body struct {
		OK     bool `json:"ok"`
		Result struct {
			MessageID int64 `json:"message_id"`
		} `json:"result"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil || !body.OK || body.Result.MessageID == 0 {
		return fmt.Errorf("Telegram did not confirm delivery")
	}
	return nil
}

func runSubscriptionReminders(db *gorm.DB, now time.Time, send func(context.Context, string) error) error {
	today := now.In(vietnamTime)
	for _, days := range reminderDays {
		y, m, d := today.AddDate(0, 0, days).Date()
		expiresOn := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		var ids []uint64
		if err := db.Model(&model.Subscription{}).
			Where("active AND expires_on = ?", expiresOn).Pluck("id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			if err := deliverSubscriptionReminder(db, id, expiresOn, days, send); err != nil {
				logger.Warnf("subscription reminder %d (%d days): %v", id, days, err)
			}
		}
	}
	return nil
}

func deliverSubscriptionReminder(db *gorm.DB, id uint64, expiresOn time.Time, days int, send func(context.Context, string) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var sub model.Subscription
		query := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND active AND expires_on = ?", id, expiresOn).Find(&sub)
		if query.Error != nil || query.RowsAffected == 0 {
			return query.Error
		}
		reminder := model.SubscriptionReminder{SubscriptionID: id, ExpiresOn: expiresOn, DaysBefore: days, SentAt: time.Now().UTC()}
		claim := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&reminder)
		if claim.Error != nil || claim.RowsAffected == 0 {
			return claim.Error
		}
		return send(ctx, reminderMessage(sub, days))
	})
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
