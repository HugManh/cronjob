package startup

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/HugManh/cronjob/configs"
	"github.com/HugManh/cronjob/internal/routing"
	"github.com/HugManh/cronjob/internal/service"
	view "github.com/HugManh/cronjob/internal/web"
	"github.com/HugManh/cronjob/pkg/database/postgres"
	"github.com/HugManh/cronjob/pkg/logger"
)

type Shutdown = func()

type databaseClient interface {
	DB() *gorm.DB
	Close() error
}

func Server() {
	cfg := configs.Load()
	router, shutdown := create(cfg)
	defer shutdown()
	router.Start(cfg.ServerHost, cfg.ServerPort)

}

func create(cfg *configs.Config) (routing.Router, Shutdown) {

	if err := cfg.Validate(); err != nil {
		logger.Fatalf("invalid configuration: %v", err)
	}

	// Init Database
	db, err := createDatabase(cfg)
	if err != nil {
		logger.Fatalf("database connection failed: %v", err)
	}

	if cfg.Serverless() {
		err = migrateOnce(db.DB(), cfg.VercelDeploymentID)
	} else {
		err = migrate(db.DB())
	}
	if err != nil {
		logger.Fatalf("migrating database: %v", err)
	}

	tm := service.NewTaskManager(db.DB(), cfg.Serverless())
	server := &routing.ServerData{DB: db.DB(), TaskManager: tm, ServiceName: cfg.ServiceName, Version: cfg.Version()}
	clientIPHeader := ""
	if cfg.Serverless() {
		clientIPHeader = "X-Real-Ip"
		if err := view.UseEmbeddedViews(); err != nil {
			logger.Fatalf("loading templates: %v", err)
		}
		server.Webhooks = service.NewTelegramWebhooks(cfg.AppURL, cfg.AppSecret)
		server.CronSecret = cfg.CronSecret
		server.RunDueJobs = dueJobs(cfg, db.DB(), tm, server.Webhooks)
	} else {
		startJobs(cfg, db.DB(), tm)
	}
	if cfg.AuthEnabled() {
		server.Auth = view.NewAuth(cfg.AdminUsername, []string{cfg.AdminPassword, cfg.AdminPassword2}, cfg.AppSecret, cfg.Serverless())
		view.ShowLogout()
	} else {
		logger.Warnf("ADMIN_PASSWORD is not set: anyone who can reach this server can manage it")
	}

	router := routing.NewRouter(ginMode(cfg.Env), clientIPHeader)
	router.LoadControllers(server)

	shutdown := func() {
		<-tm.Cron.Stop().Done()
		db.Close()
	}

	return router, shutdown
}

// startJobs runs tasks, reminders and bot polling inside this process.
func startJobs(cfg *configs.Config, db *gorm.DB, tm *service.TaskManager) {
	logger.Info("loading tasks from database...")
	if err := tm.Startup(db); err != nil {
		logger.Fatalf("registering tasks from DB failed: %v", err)
	}
	if err := service.ScheduleSubscriptionReminders(tm.Cron, db, cfg.TelegramBotToken, cfg.TelegramChatID); err != nil {
		logger.Warnf("subscription reminders disabled: %v", err)
	}
	if err := service.ScheduleTelegramBots(tm.Cron, db); err != nil {
		logger.Fatalf("scheduling Telegram bots: %v", err)
	}
	tm.Cron.Start()
}

// dueJobs returns the work an outside scheduler starts about once a minute.
func dueJobs(cfg *configs.Config, db *gorm.DB, tm *service.TaskManager, webhooks *service.TelegramWebhooks) func(context.Context, time.Time) error {
	token, chatID := service.CheckTelegramDefaults(cfg.TelegramBotToken, cfg.TelegramChatID)
	// Only production may point bots at its address.
	deployment := ""
	if cfg.VercelEnv == "production" {
		deployment = cfg.VercelDeploymentID
	}
	return func(ctx context.Context, now time.Time) error {
		return errors.Join(
			tm.RunDueTasks(ctx, now),
			webhooks.Sync(ctx, db, deployment),
			service.RunSubscriptionSchedules(ctx, db, now, token, chatID),
		)
	}
}

func createDatabase(cfg *configs.Config) (databaseClient, error) {
	switch cfg.DBEngine {
	case "postgres", "supabase":
		return postgres.Open(postgres.Config{
			Host:     cfg.DBHost,
			Port:     cfg.DBPort,
			User:     cfg.DBUser,
			Password: cfg.DBPass,
			DBName:   cfg.DBName,
			SSLMode:  cfg.DBSSLMode,

			URL:       cfg.DatabaseURL,
			SmallPool: cfg.Serverless(),
		})
	case "mysql":
		return nil, fmt.Errorf("database engine %q is configured but no MySQL driver is implemented", cfg.DBEngine)
	default:
		return nil, fmt.Errorf("unsupported database engine %q", cfg.DBEngine)
	}
}

func ginMode(env string) string {
	if env == "production" {
		return "release"
	}
	return "debug"
}
