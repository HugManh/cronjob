package service

import (
	"context"
	"net/http"
	"time"

	"github.com/HugManh/cronjob/internal/model"
	"github.com/HugManh/cronjob/pkg/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func MigrateSubscriptionSchedules(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var plans []model.Subscription
		err := tx.Where("(active OR telegram_bot_id IS NOT NULL) AND NOT EXISTS (SELECT 1 FROM subscription_schedules WHERE legacy_subscription_id = subscriptions.id)").Find(&plans).Error
		if err != nil {
			return err
		}
		for _, plan := range plans {
			if err := CreateSubscriptionScheduleFromPlan(tx, plan); err != nil {
				return err
			}
		}
		return nil
	})
}

func CreateSubscriptionScheduleFromPlan(tx *gorm.DB, plan model.Subscription) error {
	schedule := model.SubscriptionSchedule{
		SubscriptionID: plan.ID, LegacySubscriptionID: &plan.ID, Name: "Nhắc hạn",
		Clock: plan.ReminderTime, LeadDays: plan.ReminderLeadDays, RepeatDaily: plan.ReminderRepeatDaily, Active: plan.Active,
	}
	created := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&schedule)
	if created.Error != nil || created.RowsAffected == 0 {
		return created.Error
	}
	target := model.SubscriptionScheduleTarget{ScheduleID: schedule.ID}
	if plan.TelegramBotID != nil && plan.TelegramChatID != nil {
		target.BotID, target.ChatID = *plan.TelegramBotID, *plan.TelegramChatID
	}
	if err := tx.Create(&target).Error; err != nil {
		return err
	}
	return tx.Exec(`
		INSERT INTO subscription_schedule_deliveries (schedule_id, bot_id, chat_id, expires_on, days_before, sent_at)
		SELECT ?, ?, ?, expires_on, days_before, sent_at FROM subscription_reminders WHERE subscription_id = ?
		ON CONFLICT DO NOTHING
	`, target.ScheduleID, target.BotID, target.ChatID, plan.ID).Error
}

func RunSubscriptionSchedules(ctx context.Context, db *gorm.DB, now time.Time, token, chatID string) error {
	client := newTelegramClient()
	local := now.In(vietnamTime)
	y, m, d := local.Date()
	ctx, cancel := context.WithDeadline(ctx, time.Date(y, m, d+1, 0, 0, 0, 0, vietnamTime))
	defer cancel()
	date, clock := local.Format(time.DateOnly), local.Format("15:04")
	var due []struct {
		ScheduleID uint64
		BotID      int64
		ExpiresOn  time.Time
		DaysBefore int
	}
	err := db.WithContext(ctx).Table("subscription_schedules AS schedule").
		Select("schedule.id AS schedule_id, target.bot_id, plan.expires_on, plan.expires_on - CAST(? AS date) AS days_before", date).
		Joins("JOIN subscriptions AS plan ON plan.id = schedule.subscription_id").
		Joins("JOIN subscription_schedule_targets AS target ON target.schedule_id = schedule.id").
		Joins("LEFT JOIN telegram_bots AS bot ON bot.id = target.bot_id AND bot.active").
		Joins("LEFT JOIN slacks AS slack ON slack.id = -target.bot_id AND slack.deleted_at IS NULL").
		Where("bot.id IS NOT NULL OR slack.id IS NOT NULL OR (target.bot_id = 0 AND ?)", token != "").
		Where("schedule.active AND plan.expires_on > CAST(? AS date) AND schedule.clock <= ?", date, clock).
		Where(`plan.expires_on - CAST(? AS date) = schedule.lead_days
			OR (schedule.repeat_daily AND plan.expires_on - CAST(? AS date) < schedule.lead_days)`, date, date).
		Where(`NOT EXISTS (
			SELECT 1 FROM subscription_schedule_deliveries AS delivery
			WHERE delivery.schedule_id = schedule.id AND delivery.bot_id = target.bot_id
				AND delivery.chat_id = target.chat_id AND delivery.expires_on = plan.expires_on
				AND delivery.days_before = plan.expires_on - CAST(? AS date)
		)`, date).
		Order("plan.expires_on, schedule.id, target.bot_id").Scan(&due).Error
	if err != nil {
		return err
	}
	for _, item := range due {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := deliverSubscriptionSchedule(ctx, db, client, item.ScheduleID, item.BotID, item.ExpiresOn, item.DaysBefore, clock, token, chatID); err != nil {
			logger.Warnf("subscription schedule %d, bot %d: %v", item.ScheduleID, item.BotID, err)
		}
	}
	return nil
}

func deliverSubscriptionSchedule(ctx context.Context, db *gorm.DB, client *http.Client, scheduleID uint64, botID int64, expiry time.Time, days int, clock, legacyToken, legacyChat string) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var schedule model.SubscriptionSchedule
		found := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND active AND clock <= ?", scheduleID, clock).Find(&schedule)
		if found.Error != nil || found.RowsAffected == 0 {
			return found.Error
		}
		if days < 1 || (days != schedule.LeadDays && !(schedule.RepeatDaily && days < schedule.LeadDays)) {
			return nil
		}
		var plan model.Subscription
		found = tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND expires_on = ?", schedule.SubscriptionID, expiry).Find(&plan)
		if found.Error != nil || found.RowsAffected == 0 {
			return found.Error
		}
		var target model.SubscriptionScheduleTarget
		found = tx.Where("schedule_id = ? AND bot_id = ?", scheduleID, botID).Find(&target)
		if found.Error != nil || found.RowsAffected == 0 {
			return found.Error
		}
		delivery := model.SubscriptionScheduleDelivery{
			ScheduleID: scheduleID, BotID: botID, ChatID: target.ChatID, ExpiresOn: expiry, DaysBefore: days, SentAt: time.Now().UTC(),
		}
		claim := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&delivery)
		if claim.Error != nil || claim.RowsAffected == 0 {
			return claim.Error
		}
		if target.BotID < 0 {
			return sendSubscriptionSlack(ctx, tx, client, -target.BotID, reminderMessage(plan, days))
		}
		plan.TelegramBotID, plan.TelegramChatID = nil, nil
		if target.BotID != 0 {
			plan.TelegramBotID, plan.TelegramChatID = &target.BotID, &target.ChatID
		}
		token, chatID, err := subscriptionTelegramDestination(tx, plan, legacyToken, legacyChat)
		if err != nil {
			return err
		}
		if token == "" {
			return ErrSubscriptionSendNoDestination
		}
		return sendTelegram(ctx, client, telegramAPI+token+"/sendMessage", chatID, reminderMessage(plan, days))
	})
}
