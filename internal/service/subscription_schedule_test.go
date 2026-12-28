package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestScheduleSlackDeliveryUsesSavedChannel(t *testing.T) {
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT .* FROM "slacks"`).WithArgs(int64(12)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "bot_token", "chat_id"}).AddRow(12, "test-token", "C123"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Channel string `json:"channel"`
			Text    string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Channel != "C123" || body.Text != "Nhắc hạn" ||
			r.Header.Get("Authorization") != "Bearer test-token" || r.URL.Path != "/api/chat.postMessage" {
			t.Errorf("unexpected Slack request: channel=%s path=%s err=%v", body.Channel, r.URL.Path, err)
		}
		_, _ = w.Write([]byte(`{"ok":true,"ts":"11.01"}`))
	}))
	defer server.Close()
	client := &http.Client{Transport: telegramTestTransport{server: server}}
	if err := sendSubscriptionSlack(context.Background(), db, client, 12, "Nhắc hạn"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAdditionalScheduleRoutesToItsOwnBotAndChat(t *testing.T) {
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	expiry := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "subscription_schedules" WHERE .* FOR UPDATE`).
		WithArgs(uint64(10), "09:00").
		WillReturnRows(sqlmock.NewRows([]string{"id", "subscription_id", "active", "clock", "lead_days"}).AddRow(10, 5, true, "09:00", 3))
	mock.ExpectQuery(`SELECT .* FROM "subscriptions" WHERE .* FOR UPDATE`).
		WithArgs(uint64(5), expiry).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "expires_on", "seats", "telegram_bot_id", "telegram_chat_id"}).
			AddRow(5, "Gói thử nghiệm", expiry, 2, 11, 111))
	mock.ExpectQuery(`SELECT .* FROM "subscription_schedule_targets" WHERE`).
		WithArgs(uint64(10), int64(22)).
		WillReturnRows(sqlmock.NewRows([]string{"schedule_id", "bot_id", "chat_id"}).AddRow(10, 22, -222))
	mock.ExpectExec(`INSERT INTO "subscription_schedule_deliveries"`).
		WithArgs(uint64(10), int64(22), int64(-222), expiry, 3, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT "token" FROM "telegram_bots" WHERE`).WithArgs(int64(22)).
		WillReturnRows(sqlmock.NewRows([]string{"token"}).AddRow("22:mock"))
	mock.ExpectCommit()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["chat_id"] != "-222" ||
			r.URL.Path != "/bot22:mock/sendMessage" {
			t.Errorf("unexpected destination: %s, %s (%v)", r.URL.Path, body["chat_id"], err)
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	defer server.Close()
	client := &http.Client{Transport: telegramTestTransport{server: server}}
	if err := deliverSubscriptionSchedule(context.Background(), db, client, 10, 22, expiry, 3, "09:00", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
