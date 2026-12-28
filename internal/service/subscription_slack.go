package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/HugManh/cronjob/internal/model"
	"gorm.io/gorm"
)

func SendSubscriptionNowToSlack(ctx context.Context, db *gorm.DB, plan model.Subscription, configID int64) error {
	days, midnight := subscriptionReminderWindow(plan, time.Now())
	if days < 1 {
		return ErrSubscriptionSendExpired
	}
	ctx, cancel := context.WithDeadline(ctx, midnight)
	defer cancel()
	return sendSubscriptionSlack(ctx, db.WithContext(ctx), newTelegramClient(), configID, reminderMessage(plan, days))
}

func sendSubscriptionSlack(ctx context.Context, db *gorm.DB, client *http.Client, configID int64, message string) error {
	var config model.Slack
	found := db.Select("id", "bot_token", "chat_id").Find(&config, configID)
	if found.Error != nil {
		return found.Error
	}
	if found.RowsAffected == 0 || config.BotToken == "" || config.ChatID == "" {
		return ErrSubscriptionSendNoDestination
	}
	payload, err := json.Marshal(map[string]any{
		"channel": config.ChatID, "text": message, "mrkdwn": false, "unfurl_links": false, "unfurl_media": false,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://slack.com/api/chat.postMessage", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+config.BotToken)
	res, err := client.Do(req)
	if err != nil {
		return errors.New("Slack request failed")
	}
	defer res.Body.Close()
	var result struct {
		OK bool   `json:"ok"`
		TS string `json:"ts"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&result) != nil || !result.OK || result.TS == "" {
		return errors.New("Slack did not confirm delivery")
	}
	return nil
}
