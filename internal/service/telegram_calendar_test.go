package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/HugManh/cronjob/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestTelegramCalendarSavesChosenDateAndCustomTime(t *testing.T) {
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 4, 12, 0, 0, 0, time.UTC)
	date := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	bot := model.TelegramBot{ID: 42}
	cb := telegramCallback{ID: "abc", Data: "plan:date:2027-01-10"}
	cb.Message.ID, cb.Message.Chat.ID, cb.Message.Chat.Type = 11, 123, "private"
	cb.From.ID = 123

	mock.ExpectBegin()
	mock.ExpectExec("SAVEPOINT").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`INSERT INTO "telegram_plan_drafts"`).WithArgs(int64(42), int64(123), date).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/answerCallbackQuery":
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		case "/editMessageText":
			var payload struct {
				Text string `json:"text"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || !strings.Contains(payload.Text, "10/01/2027") {
				t.Errorf("invalid date prompt: %s", payload.Text)
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":11}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	if err := db.Transaction(func(tx *gorm.DB) error {
		return (telegramUpdate{Callback: &cb}).handleInteraction(context.Background(), tx, server.Client(), server.URL, bot, now)
	}); err != nil {
		t.Fatal(err)
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "telegram_plan_drafts" WHERE bot_id = .* AND chat_id =`).
		WithArgs(int64(42), int64(123)).
		WillReturnRows(sqlmock.NewRows([]string{"bot_id", "chat_id", "expires_on"}).AddRow(42, 123, date))
	mock.ExpectExec("SAVEPOINT").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`INSERT INTO "subscriptions".*RETURNING "id"`).
		WithArgs("ChatGPT Business", date, 5, true, true, "19:30", 1, false, "", int64(42), int64(123)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	expectTelegramPlanSchedule(mock)
	mock.ExpectExec(`DELETE FROM "telegram_plan_drafts" WHERE bot_id = .* AND chat_id =`).
		WithArgs(int64(42), int64(123)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := db.Transaction(func(tx *gorm.DB) error {
		return completeTelegramPlanDraft(tx, 42, 123, "ChatGPT Business | 5 | 19:30", now, func(reply string) error {
			if !strings.Contains(reply, "Giờ nhắc: 19:30") {
				t.Errorf("invalid confirmation: %s", reply)
			}
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
