package view

import (
	"context"
	"net/http"
	"time"

	"github.com/HugManh/cronjob/pkg/logger"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	HealthPath = "/health"
	ReadyPath  = "/health/ready"
	// The outside scheduler calls every minute, so this allows a few missed calls.
	schedulerMaxAge = 5 * time.Minute
)

type healthCheck struct {
	Status    string `json:"status"`
	LatencyMs int64  `json:"latencyMs,omitempty"`
	Message   string `json:"message,omitempty"`
}

type healthReport struct {
	Status    string                 `json:"status"`
	Service   string                 `json:"service"`
	Version   string                 `json:"version,omitempty"`
	Uptime    int64                  `json:"uptime"`
	Timestamp string                 `json:"timestamp"`
	Checks    map[string]healthCheck `json:"checks,omitempty"`
}

// RegisterHealth adds public health endpoints that follow Dino Monitor's contract.
// lastRun reports when the outside scheduler last ran, and is nil when jobs run in this process.
func RegisterHealth(router gin.IRoutes, db *gorm.DB, service, version string, lastRun func(context.Context) (time.Time, error)) {
	started := time.Now()
	report := func(c *gin.Context, status string, checks map[string]healthCheck) {
		code := http.StatusOK
		if status == "down" {
			code = http.StatusServiceUnavailable
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(code, healthReport{
			Status: status, Service: service, Version: version, Checks: checks,
			Uptime: int64(time.Since(started).Seconds()), Timestamp: time.Now().UTC().Format(time.RFC3339),
		})
	}
	router.GET(HealthPath, func(c *gin.Context) { report(c, "ok", nil) })
	router.GET(ReadyPath, func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		start := time.Now()
		// This page is public, so errors are only written to the log.
		if err := db.WithContext(ctx).Exec("SELECT 1").Error; err != nil {
			logger.Errorf("health check database: %v", err)
			report(c, "down", map[string]healthCheck{"database": {Status: "down", Message: "không kết nối được"}})
			return
		}
		status := "ok"
		checks := map[string]healthCheck{"database": {Status: "ok", LatencyMs: time.Since(start).Milliseconds()}}
		if lastRun != nil {
			scheduler := healthCheck{Status: "ok"}
			last, err := lastRun(ctx)
			switch {
			case err != nil:
				logger.Errorf("health check scheduler: %v", err)
				scheduler = healthCheck{Status: "degraded", Message: "không đọc được lần chạy cuối"}
			case last.IsZero():
				scheduler = healthCheck{Status: "degraded", Message: "cron chưa chạy lần nào"}
			case time.Since(last) > schedulerMaxAge:
				scheduler = healthCheck{Status: "degraded", Message: "cron ngừng chạy từ " + last.UTC().Format(time.RFC3339)}
			}
			checks["scheduler"] = scheduler
			if scheduler.Status != "ok" {
				status = "degraded"
			}
		}
		report(c, status, checks)
	})
}
