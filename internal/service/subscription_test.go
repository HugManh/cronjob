package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/robfig/cron/v3"
)

func TestSubscriptionReminderSchedule(t *testing.T) {
	scheduler := cron.New(cron.WithSeconds(), cron.WithLocation(time.UTC))
	if err := ScheduleSubscriptionReminders(scheduler, nil, "", ""); err != nil || len(scheduler.Entries()) != 0 {
		t.Fatal("scheduler should stay disabled without Telegram configuration")
	}
	if err := ScheduleSubscriptionReminders(scheduler, nil, "1:test", "-42"); err != nil {
		t.Fatal(err)
	}
	entries := scheduler.Entries()
	if len(entries) != 1 {
		t.Fatalf("got %d jobs, want 1", len(entries))
	}
	before := time.Date(2027, 1, 4, 0, 59, 59, 0, time.UTC)
	want := before.Add(time.Second)
	if next := entries[0].Schedule.Next(before); !next.Equal(want) {
		t.Fatalf("next: %s, want 08:00 ICT (%s)", next, want)
	}
	if retry := entries[0].Schedule.Next(want); !retry.Equal(want.Add(5 * time.Minute)) {
		t.Fatalf("retry: %s, want five minutes later", retry)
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
