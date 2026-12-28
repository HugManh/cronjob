package startup

import (
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	gormlogger "gorm.io/gorm/logger"

	"github.com/HugManh/cronjob/internal/model"
	"github.com/HugManh/cronjob/internal/service"
)

const (
	schemaState = "schema_migrated_for"
	// migrationLock is an arbitrary number that identifies this app's migrations.
	migrationLock = 7302194461
)

var migratedModels = []any{
	&model.AppState{}, &model.TaskLog{}, &model.LoginAttempt{},
	&model.Subscription{}, &model.SubscriptionReminder{}, &model.TelegramBot{}, &model.TelegramPlanDraft{},
	&model.SubscriptionSchedule{}, &model.SubscriptionScheduleTarget{}, &model.SubscriptionScheduleDelivery{},
}

// baseModels have tables that Docker creates from db/create_table.sql.
var baseModels = []any{&model.Task{}, &model.Slack{}}

func migrate(db *gorm.DB) error {
	for _, table := range baseModels {
		if db.Migrator().HasTable(table) {
			continue
		}
		if err := db.Migrator().CreateTable(table); err != nil {
			return err
		}
	}
	if err := db.AutoMigrate(migratedModels...); err != nil {
		return err
	}
	return service.MigrateSubscriptionSchedules(db)
}

// migrateOnce migrates on the first start of a deployment and is quick on later starts.
func migrateOnce(db *gorm.DB, deployment string) error {
	migrated := func(tx *gorm.DB) bool {
		var count int64
		// This fails on an empty database, where the table does not exist yet.
		quiet := tx.Session(&gorm.Session{Logger: gormlogger.Discard})
		err := quiet.Model(&model.AppState{}).Where("key = ? AND value = ?", schemaState, deployment).Count(&count).Error
		return err == nil && count > 0
	}
	if deployment != "" && migrated(db) {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", migrationLock).Error; err != nil {
			return err
		}
		if !tx.Migrator().HasTable(&model.AppState{}) {
			if err := requireEmptySchema(tx); err != nil {
				return err
			}
		}
		if err := tx.AutoMigrate(&model.AppState{}); err != nil {
			return err
		}
		if deployment != "" && migrated(tx) {
			return nil
		}
		if err := migrate(tx); err != nil {
			return err
		}
		if err := lockDownTables(tx); err != nil {
			return err
		}
		return tx.Clauses(clause.OnConflict{UpdateAll: true}).
			Create(&model.AppState{Key: schemaState, Value: deployment}).Error
	})
}

// requireEmptySchema keeps a first start from adding tables among those of another application.
func requireEmptySchema(tx *gorm.DB) error {
	var tables int64
	err := tx.Raw("SELECT count(*) FROM information_schema.tables WHERE table_schema = current_schema()").Scan(&tables).Error
	if err != nil {
		return err
	}
	if tables > 0 {
		return errors.New("the database schema already has tables of another application: add ?schema=cronjob to DATABASE_URL")
	}
	return nil
}

// lockDownTables hides the tables from the HTTP API that Supabase offers for
// the public schema. The application connects as the owner, who is not affected.
func lockDownTables(tx *gorm.DB) error {
	for _, table := range append(append([]any{}, baseModels...), migratedModels...) {
		statement := &gorm.Statement{DB: tx}
		if err := statement.Parse(table); err != nil {
			return err
		}
		if err := tx.Exec("ALTER TABLE ? ENABLE ROW LEVEL SECURITY", clause.Table{Name: statement.Schema.Table}).Error; err != nil {
			return fmt.Errorf("enable row security on %s: %w", statement.Schema.Table, err)
		}
	}
	return nil
}
