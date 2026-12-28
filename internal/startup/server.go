package startup

import (
	"fmt"

	"gorm.io/gorm"

	"github.com/HugManh/cronjob/configs"
	"github.com/HugManh/cronjob/internal/model"
	"github.com/HugManh/cronjob/internal/routing"
	"github.com/HugManh/cronjob/internal/service"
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

	// Init Database
	db, err := createDatabase(cfg)
	if err != nil {
		logger.Fatalf("database connection failed: %v", err)
	}

	if err := db.DB().AutoMigrate(&model.Subscription{}, &model.SubscriptionReminder{}, &model.TelegramBot{}, &model.TelegramPlanDraft{},
		&model.SubscriptionSchedule{}, &model.SubscriptionScheduleTarget{}, &model.SubscriptionScheduleDelivery{}); err != nil {
		logger.Fatalf("migrating subscription and Telegram tables: %v", err)
	}
	if err := service.MigrateSubscriptionSchedules(db.DB()); err != nil {
		logger.Fatalf("migrating existing reminder schedules: %v", err)
	}

	// Init TaskManager
	tm := service.NewTaskManager()

	// Register tasks from DB
	logger.Info("loading tasks from database...")
	if err := tm.Startup(db.DB()); err != nil {
		logger.Fatalf("registering tasks from DB failed: %v", err)
	}

	if err := service.ScheduleSubscriptionReminders(tm.Cron, db.DB(), cfg.TelegramBotToken, cfg.TelegramChatID); err != nil {
		logger.Warnf("subscription reminders disabled: %v", err)
	}
	if err := service.ScheduleTelegramBots(tm.Cron, db.DB()); err != nil {
		logger.Fatalf("scheduling Telegram bots: %v", err)
	}
	tm.Cron.Start()

	router := routing.NewRouter(ginMode(cfg.Env))
	router.LoadControllers(db.DB(), tm)

	shutdown := func() {
		<-tm.Cron.Stop().Done()
		db.Close()
	}

	return router, shutdown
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
