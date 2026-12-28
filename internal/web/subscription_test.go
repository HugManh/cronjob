package view

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CloudyKit/jet/v6"
	"github.com/HugManh/cronjob/internal/model"
	"github.com/gin-gonic/gin"
)

func TestSubscriptionViews(t *testing.T) {
	originalViews := views
	views = jet.NewSet(jet.NewOSFileSystemLoader(filepath.Join("..", "..", "views")))
	t.Cleanup(func() { views = originalViews })
	day := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	plan := model.Subscription{ID: 1, Name: "ChatGPT <Business>", Seats: 5, ExpiresOn: day, Active: true}
	list := make(jet.VarMap)
	list.Set("Plans", []subscriptionListEntry{{Subscription: plan, ActiveSchedules: 1}})
	list.Set("History", []struct {
		model.SubscriptionReminder
		Name string
	}{{model.SubscriptionReminder{ExpiresOn: day, SentAt: day, DaysBefore: 7}, plan.Name}})
	form := make(jet.VarMap)
	form.Set("Plan", plan)
	form.Set("Expiry", "2027-01-11")
	form.Set("Error", "")
	form.Set("Action", "/view/subscriptions/1")
	for _, test := range []struct {
		template string
		vars     jet.VarMap
		want     string
	}{
		{"subscriptions/list", list, "11/01/2027"},
		{"subscriptions/form", form, "2027-01-11"},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		renderSubscriptionPage(c, test.template, 200, test.vars)
		if w.Code != 200 || !strings.Contains(w.Body.String(), test.want) ||
			!strings.Contains(w.Body.String(), "ChatGPT &lt;Business&gt;") {
			t.Fatalf("%s = %d: %s", test.template, w.Code, w.Body.String())
		}
		if test.template == "subscriptions/list" && !strings.Contains(w.Body.String(), `action="/view/subscriptions/1/send"`) {
			t.Fatal("list is missing the manual send action")
		}
	}
}
