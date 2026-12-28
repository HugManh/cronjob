package model

import "time"

type SubscriptionSchedule struct {
	ID                   uint64  `gorm:"primaryKey"`
	SubscriptionID       uint64  `gorm:"not null;index"`
	LegacySubscriptionID *uint64 `gorm:"uniqueIndex"`
	Name                 string  `gorm:"size:100;not null"`
	Clock                string  `gorm:"size:5;not null"`
	LeadDays             int     `gorm:"not null;check:lead_days >= 1"`
	RepeatDaily          bool    `gorm:"not null"`
	Active               bool    `gorm:"not null"`
}

type SubscriptionScheduleTarget struct {
	ScheduleID uint64 `gorm:"primaryKey;autoIncrement:false"`
	// Positive IDs reference Telegram bots, zero uses application configuration,
	// and negative IDs reference saved Slack configurations.
	BotID  int64 `gorm:"primaryKey;autoIncrement:false"`
	ChatID int64 `gorm:"not null"`
}

type SubscriptionScheduleDelivery struct {
	ScheduleID uint64    `gorm:"primaryKey;autoIncrement:false"`
	BotID      int64     `gorm:"primaryKey;autoIncrement:false"`
	ChatID     int64     `gorm:"primaryKey;autoIncrement:false"`
	ExpiresOn  time.Time `gorm:"type:date;primaryKey"`
	DaysBefore int       `gorm:"primaryKey;autoIncrement:false"`
	SentAt     time.Time
}
