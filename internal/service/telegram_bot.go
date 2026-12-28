package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/HugManh/cronjob/internal/model"
	"github.com/HugManh/cronjob/pkg/logger"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const telegramAPI = "https://api.telegram.org/bot"

var telegramUsernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

type telegramHTTPError int

func (e telegramHTTPError) Error() string {
	return fmt.Sprintf("Telegram returned HTTP %d", e)
}

func newTelegramClient() *http.Client {
	return &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func telegramRequest(ctx context.Context, client *http.Client, endpoint string, data, result any) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return errors.New("cannot create Telegram request")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		// HTTP client errors can contain the request URL, including the bot token.
		return errors.New("Telegram request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return telegramHTTPError(res.StatusCode)
	}
	body := struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}{}
	if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&body); err != nil ||
		!body.OK || len(body.Result) == 0 || bytes.Equal(body.Result, []byte("null")) {
		return errors.New("Telegram returned an invalid response")
	}
	if err := json.Unmarshal(body.Result, result); err != nil {
		return errors.New("Telegram returned an invalid response")
	}
	return nil
}

// VerifyTelegramBot checks that the token identifies a bot no other service is receiving messages for.
func VerifyTelegramBot(ctx context.Context, token string, webhooks *TelegramWebhooks) (int64, string, error) {
	if len(token) > 128 || !telegramTokenPattern.MatchString(token) {
		return 0, "", errors.New("Token bot không đúng định dạng.")
	}
	client := newTelegramClient()
	endpoint := telegramAPI + token
	var bot struct {
		ID       int64  `json:"id"`
		IsBot    bool   `json:"is_bot"`
		Username string `json:"username"`
	}
	if err := telegramRequest(ctx, client, endpoint+"/getMe", struct{}{}, &bot); err != nil {
		return 0, "", errors.New("Không xác minh được token với Telegram.")
	}
	if bot.ID <= 0 || !bot.IsBot || !telegramUsernamePattern.MatchString(bot.Username) {
		return 0, "", errors.New("Telegram không trả về thông tin bot hợp lệ.")
	}
	var webhook struct {
		URL string `json:"url"`
	}
	if err := telegramRequest(ctx, client, endpoint+"/getWebhookInfo", struct{}{}, &webhook); err != nil {
		return 0, "", errors.New("Không kiểm tra được webhook của bot.")
	}
	if webhook.URL != "" && (webhooks == nil || webhook.URL != webhooks.url(bot.ID)) {
		return 0, "", errors.New("Bot đang dùng webhook. Hãy tắt webhook ở dịch vụ cũ trước khi kết nối.")
	}
	return bot.ID, bot.Username, nil
}

var telegramUpdateTypes = []string{"message", "callback_query"}

type telegramUpdate struct {
	ID       int64             `json:"update_id"`
	Message  telegramMessage   `json:"message"`
	Callback *telegramCallback `json:"callback_query"`
}

type telegramMessage struct {
	ID   int64  `json:"message_id"`
	Text string `json:"text"`
	Chat struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
	From struct {
		IsBot bool `json:"is_bot"`
	} `json:"from"`
}

type telegramCallback struct {
	ID      string          `json:"id"`
	Data    string          `json:"data"`
	Message telegramMessage `json:"message"`
	From    struct {
		ID int64 `json:"id"`
	} `json:"from"`
}

func ScheduleTelegramBots(scheduler *cron.Cron, db *gorm.DB) error {
	client := newTelegramClient()
	job := cron.FuncJob(func() {
		var ids []int64
		if err := db.Model(&model.TelegramBot{}).Where("active").Order("id").Pluck("id", &ids).Error; err != nil {
			logger.Errorf("load active Telegram bots: %v", err)
			return
		}
		var jobs sync.WaitGroup
		slots := make(chan struct{}, 4)
		for _, id := range ids {
			slots <- struct{}{}
			jobs.Add(1)
			go func(id int64) {
				defer jobs.Done()
				defer func() { <-slots }()
				if err := pollTelegramBot(db, client, id); err != nil {
					logger.Warnf("poll Telegram bot %d: %v", id, err)
				}
			}(id)
		}
		jobs.Wait()
	})
	_, err := scheduler.AddJob("@every 2s", cron.SkipIfStillRunning(cron.DefaultLogger)(job))
	return err
}

func pollTelegramBot(db *gorm.DB, client *http.Client, id int64) error {
	var pollError error
	err := db.Transaction(func(tx *gorm.DB) error {
		var bot model.TelegramBot
		query := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("id = ? AND active", id).Find(&bot)
		if query.Error != nil || query.RowsAffected == 0 {
			return query.Error
		}

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		endpoint := telegramAPI + bot.Token
		var updates []telegramUpdate
		params := map[string]any{"offset": bot.UpdateOffset, "timeout": 8, "limit": 20, "allowed_updates": telegramUpdateTypes}
		if err := telegramRequest(ctx, client, endpoint+"/getUpdates", params, &updates); err != nil {
			return err
		}
		offset := bot.UpdateOffset
		if len(updates) == 0 {
			// Telegram has confirmed the previous offset. Avoid retaining it through a long idle period.
			offset = 0
		}
		for _, update := range updates {
			if update.ID < offset {
				continue
			}
			if err := update.handleInteraction(ctx, tx, client, endpoint, bot, time.Now()); err != nil {
				pollError = err
				break
			}
			offset = update.ID + 1
		}
		if offset != bot.UpdateOffset {
			return tx.Model(&bot).Update("update_offset", offset).Error
		}
		return nil
	})
	return errors.Join(err, pollError)
}
