package model

import "time"

type Subscription struct {
	ID        uint64    `gorm:"primaryKey"`
	Name      string    `gorm:"size:150;not null"`
	ExpiresOn time.Time `gorm:"type:date;not null;index"`
	Seats     int       `gorm:"not null;check:seats > 0"`
	Confirmed bool      `gorm:"not null"`
	Active    bool      `gorm:"not null"`
	Note      string    `gorm:"type:text;not null"`
}

type SubscriptionReminder struct {
	SubscriptionID uint64    `gorm:"primaryKey;autoIncrement:false"`
	ExpiresOn      time.Time `gorm:"type:date;primaryKey"`
	DaysBefore     int       `gorm:"primaryKey;autoIncrement:false"`
	SentAt         time.Time
}
