package view

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/CloudyKit/jet/v6"
	"github.com/CloudyKit/jet/v6/loaders/httpfs"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/HugManh/cronjob/internal/repository"
	"github.com/HugManh/cronjob/internal/service"
	"github.com/HugManh/cronjob/pkg/httpx"
	"github.com/HugManh/cronjob/pkg/logger"
	templates "github.com/HugManh/cronjob/views"
)

// views reads templates from disk on every request until UseEmbeddedViews is called.
var views = jet.NewSet(
	jet.NewOSFileSystemLoader("./views"),
	jet.DevelopmentMode(true),
)

// UseEmbeddedViews serves the templates built into the binary.
func UseEmbeddedViews() error {
	loader, err := httpfs.NewLoader(http.FS(templates.Files))
	if err != nil {
		return err
	}
	views = jet.NewSet(loader)
	return nil
}

// ShowLogout adds the logout button to the page header.
func ShowLogout() {
	views.AddGlobal("AuthEnabled", true)
}

func Init() {
	cwd, err := os.Getwd()
	if err != nil {
		logger.Fatal(err)
	}
	logger.Infof("working directory: %s", cwd)
}

func Home(c *gin.Context) {
	vars := make(jet.VarMap)
	vars.Set("Title", "Trang chủ")
	renderPage(c, "pages/home", http.StatusOK, vars)
}

func renderPage(c *gin.Context, name string, status int, vars jet.VarMap) {
	tmpl, err := views.GetTemplate(name)
	if err != nil {
		logger.Errorf("load template %s: %v", name, err)
		c.String(http.StatusInternalServerError, "Không thể tải trang.")
		return
	}

	var html strings.Builder
	if err := tmpl.Execute(&html, vars, nil); err != nil {
		logger.Errorf("render template %s: %v", name, err)
		c.String(http.StatusInternalServerError, "Không thể tải trang.")
		return
	}
	c.Data(status, "text/html; charset=utf-8", []byte(html.String()))
}

// sameOrigin checks the browser's Origin header. Pages on other sites cannot set X-Forwarded-Host.
func sameOrigin(c *gin.Context) bool {
	origin, err := url.Parse(c.GetHeader("Origin"))
	if err != nil || origin.Host == "" || (origin.Scheme != "http" && origin.Scheme != "https") {
		return false
	}
	return origin.Host == c.Request.Host || origin.Host == c.GetHeader("X-Forwarded-Host")
}

func parseWebForm(c *gin.Context) bool {
	if !sameOrigin(c) {
		c.String(http.StatusForbidden, "Vui lòng gửi biểu mẫu từ giao diện ứng dụng.")
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	if err := c.Request.ParseForm(); err != nil {
		c.String(http.StatusBadRequest, "Biểu mẫu không hợp lệ.")
		return false
	}
	return true
}

// Render HTML views
func RegisterRoutes(rg *gin.RouterGroup, db *gorm.DB, tm *service.TaskManager, webhooks *service.TelegramWebhooks) {
	registerSubscriptions(rg, db)
	registerTelegramBots(rg, db, webhooks)
	taskRepo := repository.NewTaskRepository(db)
	taskService := service.NewTaskService(taskRepo, tm)
	slackRepo := repository.NewSlackRepository(db)
	slackService := service.NewSlackService(slackRepo)

	tasks := rg.Group("/tasks")
	tasks.GET("/", func(c *gin.Context) {
		tmpl, err := views.GetTemplate("tasks/list")
		if err != nil {
			c.String(http.StatusInternalServerError, "template error: %v", err)
			return
		}

		err = tmpl.Execute(c.Writer, nil, nil)
		if err != nil {
			c.String(http.StatusInternalServerError, fmt.Sprintf("render error: %v", err))
		}
	})
	tasks.GET("/items", func(c *gin.Context) {
		params := httpx.ParseQueryParams(c)
		tasks, _, err := taskService.GetTasks(params)
		if err != nil {
			c.String(http.StatusNotFound, "tasks not found: %v", err)
			return
		}

		tmpl, err := views.GetTemplate("tasks/items")
		if err != nil {
			c.String(http.StatusInternalServerError, "template error: %v", err)
			return
		}

		vars := make(jet.VarMap)
		vars.Set("tasks", tasks)

		err = tmpl.Execute(c.Writer, vars, tasks)
		if err != nil {
			c.String(http.StatusInternalServerError, fmt.Sprintf("render error: %v", err))
		}
	})
	tasks.GET("/new", func(c *gin.Context) {
		tmpl, err := views.GetTemplate("tasks/new")
		if err != nil {
			c.String(http.StatusInternalServerError, "template error: %v", err)
			return
		}

		tmpl.Execute(c.Writer, nil, nil)
	})
	tasks.GET("/:id", func(c *gin.Context) {
		id := c.Param("id")
		task, err := taskService.GetTaskByID(id)
		if err != nil {
			c.String(http.StatusNotFound, "task not found: %v", err)
			return
		}

		tmpl, err := views.GetTemplate("tasks/detail")
		if err != nil {
			c.String(http.StatusInternalServerError, "template error: %v", err)
			return
		}

		vars := make(jet.VarMap)
		vars.Set("task", task)

		err = tmpl.Execute(c.Writer, vars, task)
		if err != nil {
			c.String(http.StatusInternalServerError, fmt.Sprintf("render error: %v", err))
		}
	})

	slacks := rg.Group("/slacks")
	registerSlackConfigForm(slacks, db)
	slacks.GET("/", func(c *gin.Context) {
		tmpl, err := views.GetTemplate("slacks/list")
		if err != nil {
			c.String(http.StatusInternalServerError, "template error: %v", err)
			return
		}

		if err := tmpl.Execute(c.Writer, nil, nil); err != nil {
			c.String(http.StatusInternalServerError, fmt.Sprintf("render error: %v", err))
		}
	})
	slacks.GET("/items", func(c *gin.Context) {
		params := httpx.ParseQueryParams(c)
		slacks, _, err := slackService.GetSlacks(params)
		if err != nil {
			c.String(http.StatusNotFound, "slacks not found: %v", err)
			return
		}

		tmpl, err := views.GetTemplate("slacks/items")
		if err != nil {
			c.String(http.StatusInternalServerError, "template error: %v", err)
			return
		}

		vars := make(jet.VarMap)
		vars.Set("slacks", slacks)

		if err := tmpl.Execute(c.Writer, vars, slacks); err != nil {
			c.String(http.StatusInternalServerError, fmt.Sprintf("render error: %v", err))
		}
	})

}
