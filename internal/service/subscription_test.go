package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/HugManh/cronjob/internal/model"
	"github.com/robfig/cron/v3"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestManualSubscriptionSendRequiresFutureExpiry(t *testing.T) {
	now := time.Now().In(vietnamTime)
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	botID, chatID := int64(42), int64(123)
	plan := model.Subscription{Name: "ChatGPT Business", ExpiresOn: now.AddDate(0, 0, 2), Seats: 5,
		TelegramBotID: &botID, TelegramChatID: &chatID}
	mock.ExpectQuery(`SELECT "token" FROM "telegram_bots" WHERE id = .* AND active`).
		WithArgs(botID).WillReturnRows(sqlmock.NewRows([]string{"token"}).AddRow("42:fake"))
	var sends atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["chat_id"] != "123" ||
			r.URL.Path != "/bot42:fake/sendMessage" {
			t.Errorf("unexpected request: %v", err)
		}
		sends.Add(1)
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":42}}`))
	}))
	defer server.Close()
	client := &http.Client{Transport: telegramTestTransport{server: server}}
	if err := sendSubscriptionNow(context.Background(), db, plan, "1:test", "-42", client); err != nil {
		t.Fatal(err)
	}
	plan.ExpiresOn = now
	if err := sendSubscriptionNow(context.Background(), db, plan, "1:test", "-42", client); !errors.Is(err, ErrSubscriptionSendExpired) {
		t.Fatalf("expected same-day rejection, got %v", err)
	}
	if got := sends.Load(); got != 1 {
		t.Fatalf("expected one Telegram request, got %d", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReminderScheduleStopsBeforeExpiry(t *testing.T) {
	for _, tc := range []struct {
		label    string
		lead     int
		daily    bool
		expected []int
	}{
		{"default", model.DefaultReminderLeadDays, false, []int{1}},
		{"single earlier", 3, false, []int{3}},
		{"daily", 3, true, []int{1, 2, 3}},
		{"daily beginning one day early", 1, true, []int{1}},
		{"invalid lead", 0, true, nil},
	} {
		t.Run(tc.label, func(t *testing.T) {
			plan := model.Subscription{ReminderLeadDays: tc.lead, ReminderRepeatDaily: tc.daily}
			for day := -2; day <= 5; day++ {
				want := false
				for _, expected := range tc.expected {
					want = want || day == expected
				}
				if got := plan.RemindsOn(day); got != want {
					t.Errorf("days before expiry %d: got %v, want %v", day, got, want)
				}
			}
		})
	}
}

func TestSubscriptionReminderSchedule(t *testing.T) {
	scheduler := cron.New(cron.WithSeconds(), cron.WithLocation(time.UTC))
	if err := ScheduleSubscriptionReminders(scheduler, nil, "", ""); err != nil || len(scheduler.Entries()) != 1 {
		t.Fatal("scheduler should run for managed bots without the web reminder configuration")
	}
	scheduler = cron.New(cron.WithSeconds(), cron.WithLocation(time.UTC))
	if err := ScheduleSubscriptionReminders(scheduler, nil, "1:test", "-42"); err != nil {
		t.Fatal(err)
	}
	entries := scheduler.Entries()
	if len(entries) != 1 {
		t.Fatalf("got %d jobs, want 1", len(entries))
	}
	before := time.Date(2027, 1, 4, 13, 29, 59, 0, time.UTC)
	want := before.Add(time.Second)
	if next := entries[0].Schedule.Next(before); !next.Equal(want) {
		t.Fatalf("next: %s, want %s", next, want)
	}
	if retry := entries[0].Schedule.Next(want); !retry.Equal(want.Add(time.Minute)) {
		t.Fatalf("retry: %s, want one minute later", retry)
	}
}

func TestTelegramReminderRequiresDeliveryConfirmation(t *testing.T) {
	for _, test := range []struct {
		name      string
		body      string
		wantError bool
	}{
		{"accepted", `{"ok":true,"result":{"message_id":42}}`, false},
		{"failed", `{"ok":false}`, true},
		{"unconfirmed", `{"ok":true,"result":{}}`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload map[string]string
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil ||
					r.Method != http.MethodPost || payload["chat_id"] != "-42" || payload["text"] != "Nhắc hạn" {
					t.Errorf("incorrect Telegram request: %+v", payload)
				}
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			if err := sendTelegram(context.Background(), server.Client(), server.URL, "-42", "Nhắc hạn"); (err != nil) != test.wantError {
				t.Fatalf("unexpected send result: %v", err)
			}
		})
	}
}
