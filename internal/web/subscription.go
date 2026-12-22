package view

import (
	"bytes"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CloudyKit/jet/v6"
	"github.com/HugManh/cronjob/internal/model"
	"github.com/HugManh/cronjob/pkg/logger"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const subscriptionsURL = "/view/subscriptions/"

func registerSubscriptions(rg *gin.RouterGroup, db *gorm.DB) {
	subscriptions := rg.Group("/subscriptions")
	subscriptions.GET("/", func(c *gin.Context) {
		var plans []model.Subscription
		if err := db.WithContext(c.Request.Context()).Order("active DESC, expires_on, id").Find(&plans).Error; err != nil {
			subscriptionError(c, err)
			return
		}
		var history []struct {
			model.SubscriptionReminder
			Name string
		}
		if err := db.WithContext(c.Request.Context()).Model(&model.SubscriptionReminder{}).
			Select("subscription_reminders.*, subscriptions.name").
			Joins("JOIN subscriptions ON subscriptions.id = subscription_reminders.subscription_id").
			Order("sent_at DESC").Limit(30).Scan(&history).Error; err != nil {
			subscriptionError(c, err)
			return
		}
		for index := range history {
			history[index].SentAt = history[index].SentAt.In(time.FixedZone("ICT", 7*60*60))
		}
		vars := make(jet.VarMap)
		vars.Set("Plans", plans)
		vars.Set("History", history)
		renderSubscriptionPage(c, "subscriptions/list", http.StatusOK, vars)
	})

	form := func(c *gin.Context) {
		var plan model.Subscription
		var expiry string
		var id uint64
		if rawID := c.Param("id"); rawID != "" {
			parsedID, err := strconv.ParseUint(rawID, 10, 63)
			if err != nil || parsedID == 0 {
				c.String(http.StatusNotFound, "Không tìm thấy gói.")
				return
			}
			id = parsedID
		}
		ctxDB := db.WithContext(c.Request.Context())
		action := subscriptionsURL + "new"
		if id != 0 {
			action = subscriptionsURL + strconv.FormatUint(id, 10)
		}
		renderForm := func(status int, message string) {
			vars := make(jet.VarMap)
			vars.Set("Plan", plan)
			vars.Set("Expiry", expiry)
			vars.Set("Action", action)
			vars.Set("Error", message)
			renderSubscriptionPage(c, "subscriptions/form", status, vars)
		}
		if c.Request.Method == http.MethodGet {
			if id == 0 {
				plan.Seats, plan.Active = 1, true
			} else {
				query := ctxDB.Find(&plan, id)
				if query.Error != nil {
					subscriptionError(c, query.Error)
					return
				}
				if query.RowsAffected == 0 {
					c.String(http.StatusNotFound, "Không tìm thấy gói.")
					return
				}
				expiry = plan.ExpiresOn.Format(time.DateOnly)
			}
			renderForm(http.StatusOK, "")
			return
		}

		origin, err := url.Parse(c.GetHeader("Origin"))
		if err != nil || origin.Host != c.Request.Host ||
			(origin.Scheme != "http" && origin.Scheme != "https") {
			c.String(http.StatusForbidden, "Vui lòng gửi biểu mẫu từ giao diện ứng dụng.")
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
		if err := c.Request.ParseForm(); err != nil {
			c.String(http.StatusBadRequest, "Biểu mẫu không hợp lệ.")
			return
		}
		plan.ID = id
		plan.Name = strings.TrimSpace(c.Request.PostForm.Get("name"))
		plan.Note = strings.TrimSpace(c.Request.PostForm.Get("note"))
		plan.Active = c.Request.PostForm.Get("active") == "1"
		plan.Confirmed = c.Request.PostForm.Get("confirmed") == "1"
		expiry = c.Request.PostForm.Get("expires")
		expiresOn, dateErr := time.Parse(time.DateOnly, expiry)
		seats, seatErr := strconv.ParseInt(c.Request.PostForm.Get("seats"), 10, 32)
		plan.Seats = int(seats)
		if plan.Name == "" || utf8.RuneCountInString(plan.Name) > 150 ||
			dateErr != nil || expiresOn.Year() < 1 || seatErr != nil || seats < 1 ||
			utf8.RuneCountInString(plan.Note) > 1000 ||
			strings.ContainsRune(plan.Name+plan.Note, 0) {
			renderForm(http.StatusUnprocessableEntity, "Kiểm tra tên gói, ngày hết hạn, số suất và ghi chú.")
			return
		}
		plan.ExpiresOn = expiresOn
		if id == 0 {
			if err := ctxDB.Create(&plan).Error; err != nil {
				subscriptionError(c, err)
				return
			}
		} else {
			result := ctxDB.Model(&plan).Select("Name", "ExpiresOn", "Seats", "Confirmed", "Active", "Note").Updates(plan)
			if result.Error != nil {
				subscriptionError(c, result.Error)
				return
			}
			if result.RowsAffected == 0 {
				c.String(http.StatusNotFound, "Không tìm thấy gói.")
				return
			}
		}
		c.Redirect(http.StatusSeeOther, subscriptionsURL)
	}
	subscriptions.GET("/new", form)
	subscriptions.POST("/new", form)
	subscriptions.GET("/:id", form)
	subscriptions.POST("/:id", form)
}

func renderSubscriptionPage(c *gin.Context, name string, status int, vars jet.VarMap) {
	tmpl, err := views.GetTemplate(name)
	if err != nil {
		subscriptionError(c, err)
		return
	}
	var buffer bytes.Buffer
	if err := tmpl.Execute(&buffer, vars, nil); err != nil {
		subscriptionError(c, err)
		return
	}
	c.Data(status, "text/html; charset=utf-8", buffer.Bytes())
}

func subscriptionError(c *gin.Context, err error) {
	logger.Errorf("subscription view: %v", err)
	c.String(http.StatusInternalServerError, "Không thể tải hoặc lưu dữ liệu gói.")
}
