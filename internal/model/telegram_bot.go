package model

import "time"

type TelegramBot struct {
	ID           int64  `gorm:"primaryKey;autoIncrement:false"`
	Username     string `gorm:"size:64;not null"`
	Name         string `gorm:"size:150;not null"`
	Token        string `gorm:"size:128;not null" json:"-"`
	Welcome      string `gorm:"type:text;not null"`
	Active       bool   `gorm:"not null"`
	UpdateOffset int64  `gorm:"not null;default:0"`
}

type TelegramPlanDraft struct {
	BotID     int64     `gorm:"primaryKey;autoIncrement:false"`
	ChatID    int64     `gorm:"primaryKey;autoIncrement:false"`
	ExpiresOn time.Time `gorm:"type:date;not null"`
}
