package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/HugManh/cronjob/internal/model"
	"github.com/HugManh/cronjob/pkg/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	gormlogger "gorm.io/gorm/logger"
)

// TelegramWebhookPath is followed by the bot ID.
const TelegramWebhookPath = "/telegram/webhook/"

const webhookSyncState = "webhooks_synced_for"

// TelegramWebhooks receives bot messages by webhook. A nil value means bots are polled instead.
type TelegramWebhooks struct {
	baseURL string
	secret  []byte
	client  *http.Client
}

func NewTelegramWebhooks(baseURL, secret string) *TelegramWebhooks {
	return &TelegramWebhooks{baseURL: baseURL, secret: []byte(secret), client: newTelegramClient()}
}

func (w *TelegramWebhooks) url(botID int64) string {
	return w.baseURL + TelegramWebhookPath + strconv.FormatInt(botID, 10)
}

func (w *TelegramWebhooks) secretToken(botID int64) string {
	mac := hmac.New(sha256.New, w.secret)
	fmt.Fprintf(mac, "telegram-webhook:%d", botID)
	return hex.EncodeToString(mac.Sum(nil))
}

// Authorized checks the secret Telegram sends back with every webhook request.
func (w *TelegramWebhooks) Authorized(botID int64, token string) bool {
	return hmac.Equal([]byte(token), []byte(w.secretToken(botID)))
}

// Apply registers the webhook of an active bot and removes it from an inactive one.
func (w *TelegramWebhooks) Apply(ctx context.Context, bot model.TelegramBot) error {
	if w == nil {
		return nil
	}
	if !bot.Active {
		return w.Remove(ctx, bot.Token)
	}
	var done bool
	return telegramRequest(ctx, w.client, telegramAPI+bot.Token+"/setWebhook", map[string]any{
		"url":          w.url(bot.ID),
		"secret_token": w.secretToken(bot.ID),
		// One connection keeps messages in order and makes a repeated update recognizable.
		"max_connections": 1,
		"allowed_updates": telegramUpdateTypes,
	}, &done)
}

func (w *TelegramWebhooks) Remove(ctx context.Context, token string) error {
	if w == nil {
		return nil
	}
	var done bool
	return telegramRequest(ctx, w.client, telegramAPI+token+"/deleteWebhook", struct{}{}, &done)
}

// Sync registers all active bots once per deployment, covering bots that were
// polled before and changes to the address or secret.
func (w *TelegramWebhooks) Sync(ctx context.Context, db *gorm.DB, deployment string) error {
	if w == nil || deployment == "" {
		return nil
	}
	db = db.WithContext(ctx)
	var synced int64
	if err := db.Model(&model.AppState{}).Where("key = ? AND value = ?", webhookSyncState, deployment).Count(&synced).Error; err != nil {
		return err
	}
	if synced > 0 {
		return nil
	}
	var bots []model.TelegramBot
	if err := db.Where("active").Order("id").Find(&bots).Error; err != nil {
		return err
	}
	var failures []error
	for _, bot := range bots {
		err := w.Apply(ctx, bot)
		if errors.Is(err, telegramHTTPError(http.StatusUnauthorized)) || errors.Is(err, telegramHTTPError(http.StatusNotFound)) {
			logger.Warnf("Telegram rejected the token of bot %d", bot.ID)
		} else if err != nil {
			failures = append(failures, fmt.Errorf("register webhook of bot %d: %w", bot.ID, err))
		}
	}
	if len(failures) > 0 {
		return errors.Join(failures...)
	}
	return db.Clauses(clause.OnConflict{UpdateAll: true}).
		Create(&model.AppState{Key: webhookSyncState, Value: deployment}).Error
}

// Handle processes one webhook request body. Telegram sends the update again after an error.
func (w *TelegramWebhooks) Handle(ctx context.Context, db *gorm.DB, botID int64, body []byte) error {
	var update telegramUpdate
	if err := json.Unmarshal(body, &update); err != nil {
		logger.Warnf("ignoring unreadable update for Telegram bot %d", botID)
		return nil
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var bot model.TelegramBot
		query := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND active", botID).Find(&bot)
		if query.Error != nil || query.RowsAffected == 0 {
			return query.Error
		}
		// Only the latest update can be repeated. Lower IDs are valid,
		// because Telegram restarts numbering after a quiet week.
		if update.ID+1 == bot.UpdateOffset {
			return nil
		}
		if err := update.handleInteraction(ctx, tx, w.client, telegramAPI+bot.Token, bot, time.Now()); err != nil {
			return err
		}
		return tx.Model(&bot).Update("update_offset", update.ID+1).Error
	})
}

// ApplyByID loads a bot's token and applies its webhook state.
func (w *TelegramWebhooks) ApplyByID(ctx context.Context, db *gorm.DB, botID int64) error {
	if w == nil {
		return nil
	}
	var bot model.TelegramBot
	silent := db.WithContext(ctx).Session(&gorm.Session{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err := silent.Where("id = ?", botID).Take(&bot).Error; err != nil {
		return err
	}
	return w.Apply(ctx, bot)
}
