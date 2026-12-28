package view

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/HugManh/cronjob/internal/service"
	"github.com/gin-gonic/gin"
)

func TestAuthRequiresLoginExceptForRoutesWithTheirOwnSecret(t *testing.T) {
	gin.SetMode(gin.TestMode)
	auth := NewAuth("admin", []string{"correct horse battery"}, strings.Repeat("s", 32), true)
	router := gin.New()
	router.Use(auth.Require)
	ok := func(c *gin.Context) { c.Status(http.StatusOK) }
	for _, path := range []string{"/", "/view/tasks/", "/api/v1/tasks/", "/login", CronPath, HealthPath, service.TelegramWebhookPath + ":id"} {
		router.GET(path, ok)
		router.POST(path, ok)
	}
	now := time.Now()
	valid := auth.newSession(now)
	otherPassword := NewAuth("admin", []string{"another password"}, strings.Repeat("s", 32), true).newSession(now)
	expired := auth.newSession(now.Add(-sessionLifetime - time.Minute))
	for _, test := range []struct {
		name, method, path, session, origin string
		want                                int
	}{
		{"page without login", "GET", "/view/tasks/", "", "", http.StatusSeeOther},
		{"API without login", "GET", "/api/v1/tasks/", "", "", http.StatusUnauthorized},
		{"unknown route without login", "GET", "/api/other", "", "", http.StatusUnauthorized},
		{"write without login", "POST", "/view/tasks/", "", "", http.StatusUnauthorized},
		{"valid session", "GET", "/api/v1/tasks/", valid, "", http.StatusOK},
		{"old password", "GET", "/api/v1/tasks/", otherPassword, "", http.StatusUnauthorized},
		{"expired", "GET", "/api/v1/tasks/", expired, "", http.StatusUnauthorized},
		{"changed expiry", "GET", "/api/v1/tasks/", "9" + valid, "", http.StatusUnauthorized},
		{"write from this site", "POST", "/api/v1/tasks/", valid, "https://example.com", http.StatusOK},
		{"write from another site", "POST", "/api/v1/tasks/", valid, "https://evil.example", http.StatusForbidden},
		{"login page", "GET", "/login", "", "", http.StatusOK},
		{"cron", "POST", CronPath, "", "", http.StatusOK},
		{"health", "GET", HealthPath, "", "", http.StatusOK},
		{"webhook", "POST", service.TelegramWebhookPath + "42", "", "", http.StatusOK},
	} {
		request := httptest.NewRequest(test.method, "http://example.com"+test.path, nil)
		if test.session != "" {
			request.AddCookie(&http.Cookie{Name: sessionCookie, Value: test.session})
		}
		if test.origin != "" {
			request.Header.Set("Origin", test.origin)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != test.want {
			t.Errorf("%s: status %d, want %d", test.name, response.Code, test.want)
		}
	}
}

func TestLoginAcceptsEitherPassword(t *testing.T) {
	auth := NewAuth("admin", []string{"first password", "second password"}, strings.Repeat("s", 32), true)
	single := NewAuth("admin", []string{"first password", ""}, strings.Repeat("s", 32), true)
	for _, test := range []struct {
		auth               *Auth
		username, password string
		want               bool
	}{
		{auth, "admin", "first password", true},
		{auth, "admin", "second password", true},
		{auth, "admin", "other", false},
		{auth, "admin", "", false},
		{auth, "other", "second password", false},
		{single, "admin", "first password", true},
		{single, "admin", "", false},
	} {
		if got := test.auth.validLogin(test.username, test.password); got != test.want {
			t.Errorf("%s / %q: %v", test.username, test.password, got)
		}
	}
}

func TestSafeNext(t *testing.T) {
	for next, want := range map[string]string{
		"/view/tasks/?page=2":  "/view/tasks/?page=2",
		"":                     "/",
		"//evil.example":       "/",
		`/\evil.example`:       "/",
		"https://evil.example": "/",
		"javascript:alert(1)":  "/",
	} {
		if got := safeNext(next); got != want {
			t.Errorf("safeNext(%q) = %q", next, got)
		}
	}
}

func TestEmbeddedViewsIncludeLogin(t *testing.T) {
	original := views
	t.Cleanup(func() { views = original })
	if err := UseEmbeddedViews(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pages/login", "pages/home", "tasks/detail", "slacks/list", "subscriptions/list", "telegram_bots/form"} {
		if _, err := views.GetTemplate(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
