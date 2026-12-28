package service

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/HugManh/cronjob/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestTelegramPlanAddRollsBackWhenReplyNeedsRetry(t *testing.T) {
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	expiry := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	bot := model.TelegramBot{ID: 42, Username: "example_bot"}
	update := telegramUpdate{}
	update.Message.Chat.ID, update.Message.Chat.Type = 123, "private"
	update.Message.Text = "/addgoi@example_bot ChatGPT Business | 10/01/2027 | 5 | Gia hạn tháng"

	mock.ExpectBegin()
	mock.ExpectExec("SAVEPOINT").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`INSERT INTO "subscriptions".*RETURNING "id"`).
		WithArgs("ChatGPT Business", expiry, 5, true, true, "08:00", 1, false, "Gia hạn tháng", int64(42), int64(123)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	expectTelegramPlanSchedule(mock)
	mock.ExpectExec("ROLLBACK TO SAVEPOINT").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	tx := db.Begin()
	if err := update.handle(tx, bot, now, func(reply string) error {
		if !strings.Contains(reply, "10/01/2027 · 5 suất") {
			t.Fatalf("unexpected confirmation: %s", reply)
		}
		return telegramHTTPError(http.StatusTooManyRequests)
	}); !errors.Is(err, telegramHTTPError(http.StatusTooManyRequests)) {
		t.Fatalf("expected retryable error, got %v", err)
	}
	if err := tx.Commit().Error; err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func expectTelegramPlanSchedule(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(`INSERT INTO "subscription_schedules".*RETURNING "id"`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(8))
	mock.ExpectExec(`INSERT INTO "subscription_schedule_targets"`).
		WithArgs(uint64(8), int64(42), int64(123)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO subscription_schedule_deliveries`).
		WithArgs(uint64(8), int64(42), int64(123), uint64(1)).WillReturnResult(sqlmock.NewResult(0, 0))
}
