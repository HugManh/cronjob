package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type telegramTestTransport struct {
	server *httptest.Server
}

func (transport telegramTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	proxyRequest := req.Clone(req.Context())
	proxyRequest.URL.Scheme = "http"
	proxyRequest.URL.Host = strings.TrimPrefix(transport.server.URL, "http://")
	return transport.server.Client().Transport.RoundTrip(proxyRequest)
}

func TestTelegramBotPollPersistsProcessedOffsetAndRetriesFailure(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .+ FROM "telegram_bots" WHERE id = \$1 AND active FOR UPDATE SKIP LOCKED`).
		WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "username", "token", "welcome", "active", "update_offset"}).
			AddRow(42, "test_example_bot", "42:fake", "Xin chào", true, 50))
	mock.ExpectExec(`UPDATE "telegram_bots" SET "update_offset"=\$1 WHERE "id" = \$2`).
		WithArgs(int64(52), int64(42)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bot42:fake/getUpdates":
			var payload struct {
				Offset int64 `json:"offset"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Offset != 50 {
				t.Errorf("invalid polling offset: %d", payload.Offset)
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":[
				{"update_id":50,"message":{"text":"/start","chat":{"id":10,"type":"group"}}},
				{"update_id":51,"message":{"text":"/start@test_example_bot ref","chat":{"id":11,"type":"private"}}},
				{"update_id":52,"message":{"text":"/help","chat":{"id":12,"type":"private"}}}
			]}`))
		case "/bot42:fake/sendMessage":
			var payload struct {
				ChatID json.RawMessage `json:"chat_id"`
				Text   string          `json:"text"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			switch strings.Trim(string(payload.ChatID), `"`) {
			case "11":
				if !strings.Contains(payload.Text, "Xin chào") {
					t.Error("welcome not sent")
				}
				_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":100}}`))
			case "12":
				w.WriteHeader(http.StatusTooManyRequests)
			default:
				t.Errorf("unexpected destination: %s", payload.ChatID)
				w.WriteHeader(http.StatusBadRequest)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := &http.Client{Transport: telegramTestTransport{server: server}}
	if err := pollTelegramBot(db, client, 42); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("expected a retryable rate limit, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
