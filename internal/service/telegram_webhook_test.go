package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/HugManh/cronjob/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func webhookFixture(t *testing.T, handler http.HandlerFunc) (*TelegramWebhooks, *gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	webhooks := NewTelegramWebhooks("https://dino.example", "0123456789abcdef0123456789abcdef")
	webhooks.client = &http.Client{Transport: telegramTestTransport{server: server}}
	return webhooks, db, mock
}

func TestWebhookSecretBelongsToOneBot(t *testing.T) {
	webhooks := NewTelegramWebhooks("https://dino.example", "0123456789abcdef0123456789abcdef")
	token := webhooks.secretToken(42)
	if !webhooks.Authorized(42, token) || webhooks.Authorized(43, token) || webhooks.Authorized(42, "") {
		t.Fatal("webhook secret is not checked per bot")
	}
}

func TestWebhookRegistration(t *testing.T) {
	var webhooks *TelegramWebhooks
	calls := 0
	webhooks, _, _ = webhookFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch r.URL.Path {
		case "/bot42:fake/setWebhook":
			var payload struct {
				URL            string `json:"url"`
				SecretToken    string `json:"secret_token"`
				MaxConnections int    `json:"max_connections"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil ||
				payload.URL != "https://dino.example/telegram/webhook/42" ||
				!webhooks.Authorized(42, payload.SecretToken) || payload.MaxConnections != 1 {
				t.Errorf("unexpected registration: %+v (%v)", payload, err)
			}
		case "/bot42:fake/deleteWebhook":
		default:
			t.Errorf("unexpected call: %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	})
	bot := model.TelegramBot{ID: 42, Token: "42:fake", Active: true}
	if err := webhooks.Apply(context.Background(), bot); err != nil {
		t.Fatal(err)
	}
	bot.Active = false
	if err := webhooks.Apply(context.Background(), bot); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("Telegram was called %d times", calls)
	}
}

func TestWebhookSkipsOnlyTheRepeatedUpdate(t *testing.T) {
	replies := 0
	webhooks, db, mock := webhookFixture(t, func(w http.ResponseWriter, r *http.Request) {
		replies++
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	})
	expectBot := func() {
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT .+ FROM "telegram_bots" WHERE id = \$1 AND active FOR UPDATE`).WithArgs(int64(42)).
			WillReturnRows(sqlmock.NewRows([]string{"id", "username", "token", "welcome", "active", "update_offset"}).
				AddRow(42, "test_example_bot", "42:fake", "Xin chào", true, 51))
	}
	message := `,"message":{"text":"/start","chat":{"id":11,"type":"private"}}}`

	expectBot()
	mock.ExpectCommit()
	if err := webhooks.Handle(context.Background(), db, 42, []byte(`{"update_id":50`+message)); err != nil {
		t.Fatal(err)
	}
	if replies != 0 {
		t.Fatal("a repeated update was answered again")
	}

	// Numbering can restart below the last update.
	expectBot()
	mock.ExpectExec(`UPDATE "telegram_bots" SET "update_offset"=\$1 WHERE "id" = \$2`).
		WithArgs(int64(8), int64(42)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := webhooks.Handle(context.Background(), db, 42, []byte(`{"update_id":7`+message)); err != nil {
		t.Fatal(err)
	}
	if replies != 1 {
		t.Fatalf("sent %d replies", replies)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
