package view

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestReadinessReportsDatabaseAndScheduler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		name            string
		databaseError   error
		last            time.Time
		code            int
		status, message string
	}{
		{"healthy", nil, time.Now().Add(-time.Minute), 200, "ok", ""},
		{"scheduler stopped", nil, time.Now().Add(-time.Hour), 200, "degraded", "ngừng chạy"},
		{"scheduler never ran", nil, time.Time{}, 200, "degraded", "chưa chạy"},
		{"database down", errors.New("secret-host refused"), time.Now(), 503, "down", "không kết nối"},
	} {
		conn, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		expected := mock.ExpectExec("SELECT 1")
		if test.databaseError != nil {
			expected.WillReturnError(test.databaseError)
		} else {
			expected.WillReturnResult(sqlmock.NewResult(0, 1))
		}
		router := gin.New()
		RegisterHealth(router, db, "cronjob", "abc", func(context.Context) (time.Time, error) { return test.last, nil })
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest("GET", ReadyPath, nil))
		var body healthReport
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if response.Code != test.code || body.Status != test.status || body.Service != "cronjob" ||
			!strings.Contains(response.Body.String(), test.message) || strings.Contains(response.Body.String(), "secret-host") {
			t.Errorf("%s: %d %s", test.name, response.Code, response.Body.String())
		}
		conn.Close()
	}
}
