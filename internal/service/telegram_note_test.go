package service

import (
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/HugManh/cronjob/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestTelegramPlanDraftMessages(t *testing.T) {
	now := time.Date(2026, 12, 28, 7, 53, 0, 0, time.UTC)
	date := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		text, name, clock, note, reply string
	}{
		// The @ in an email address must not be read as a command for another bot.
		{"claude-an@example.com | 5 | 19:30", "claude-an@example.com", "19:30", "", "✅ Đã lưu"},
		{"Claude | 5", "Claude", "08:00", "", "✅ Đã lưu"},
		{"Claude | 5 | 19:30 | an@example.com\nbinh | nhóm B", "Claude", "19:30", "an@example.com\nbinh | nhóm B", "Ghi chú: an@example.com"},
		{"Claude | 5 | an@example.com", "Claude", "08:00", "an@example.com", "Ghi chú: an@example.com"},
		{"Claude | 5 | | an@example.com", "Claude", "08:00", "an@example.com", "Ghi chú: an@example.com"},
		{"Claude | 5 | 19h30", "", "", "", "HH:MM"},
		{"Claude | 5 | 25:00 | an", "", "", "", "HH:MM"},
		{"Claude", "", "", "", "Mẫu:"},
	} {
		conn, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{SkipDefaultTransaction: true})
		if err != nil {
			t.Fatal(err)
		}
		mock.ExpectQuery(`SELECT \* FROM "telegram_plan_drafts"`).
			WillReturnRows(sqlmock.NewRows([]string{"bot_id", "chat_id", "expires_on"}).AddRow(42, 123, date))
		if test.name != "" {
			mock.ExpectBegin()
			mock.ExpectQuery(`INSERT INTO "subscriptions".*RETURNING "id"`).
				WithArgs(test.name, date, 5, true, true, test.clock, 1, false, test.note, int64(42), int64(123)).
				WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
			expectTelegramPlanSchedule(mock)
			mock.ExpectExec(`DELETE FROM "telegram_plan_drafts"`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
		}
		update := telegramUpdate{}
		update.Message.Chat.ID, update.Message.Chat.Type, update.Message.Text = 123, "private", test.text
		var reply string
		if err := update.handle(db, model.TelegramBot{ID: 42, Username: "example_bot"}, now, func(text string) error {
			reply = text
			return nil
		}); err != nil {
			t.Errorf("%q: %v", test.text, err)
		}
		if !strings.Contains(reply, test.reply) {
			t.Errorf("%q: unexpected reply %q", test.text, reply)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("%q: %v", test.text, err)
		}
		conn.Close()
	}
}

func TestTelegramIgnoresCommandForAnotherBot(t *testing.T) {
	update := telegramUpdate{}
	update.Message.Chat.ID, update.Message.Chat.Type, update.Message.Text = 123, "private", "/goiai@other_bot"
	if err := update.handle(nil, model.TelegramBot{ID: 42, Username: "example_bot"}, time.Now(), func(reply string) error {
		t.Errorf("unexpected reply %q", reply)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
