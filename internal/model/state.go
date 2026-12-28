package model

import "time"

// AppState stores small values shared by all application instances.
type AppState struct {
	Key   string `gorm:"primaryKey;size:64"`
	Value string `gorm:"type:text;not null"`
}

type TaskLog struct {
	ID        uint64    `gorm:"primaryKey"`
	TaskHash  string    `gorm:"size:64;not null;index"`
	Message   string    `gorm:"type:text;not null"`
	CreatedAt time.Time `gorm:"not null"`
}

type LoginAttempt struct {
	ID        uint64    `gorm:"primaryKey"`
	IP        string    `gorm:"size:64;not null;index:login_attempt_ip_time"`
	CreatedAt time.Time `gorm:"not null;index:login_attempt_ip_time"`
}
