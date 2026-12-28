package model

import "time"

const DefaultReminderTime = "08:00"
const DefaultReminderLeadDays = 1

type Subscription struct {
	ID                  uint64    `gorm:"primaryKey"`
	Name                string    `gorm:"size:150;not null"`
	ExpiresOn           time.Time `gorm:"type:date;not null;index"`
	Seats               int       `gorm:"not null;check:seats > 0"`
	Confirmed           bool      `gorm:"not null"`
	Active              bool      `gorm:"not null"`
	ReminderTime        string    `gorm:"size:5;not null;default:'08:00'"`
	ReminderLeadDays    int       `gorm:"not null;default:1;check:reminder_lead_days >= 1"`
	ReminderRepeatDaily bool      `gorm:"not null;default:false"`
	Note                string    `gorm:"type:text;not null"`
	TelegramBotID       *int64    `gorm:"index:subscription_telegram_chat"`
	TelegramChatID      *int64    `gorm:"index:subscription_telegram_chat"`
}

func (s Subscription) RemindsOn(daysBefore int) bool {
	return daysBefore >= 1 && (daysBefore == s.ReminderLeadDays ||
		(s.ReminderRepeatDaily && daysBefore < s.ReminderLeadDays))
}

func ParseReminderTime(value string) (string, error) {
	clock, err := time.Parse("15:04", value)
	if err != nil {
		return "", err
	}
	return clock.Format("15:04"), nil
}

type SubscriptionReminder struct {
	SubscriptionID uint64    `gorm:"primaryKey;autoIncrement:false"`
	ExpiresOn      time.Time `gorm:"type:date;primaryKey"`
	DaysBefore     int       `gorm:"primaryKey;autoIncrement:false"`
	SentAt         time.Time
}
