package postgres

import (
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	gormlogger "gorm.io/gorm/logger"
)

type Database interface {
	DB() *gorm.DB
	Close() error
}

type Config struct {
	Host     string
	Port     uint16
	User     string
	Password string
	DBName   string
	SSLMode  string
	// URL replaces the separate connection values when set.
	URL string
	// SmallPool keeps few connections open, for many short-lived instances.
	SmallPool bool
}

type database struct {
	client *gorm.DB
}

func Open(config Config) (Database, error) {
	dsn, err := config.dsn()
	if err != nil {
		return nil, err
	}

	client, err := gorm.Open(postgres.New(postgres.Config{
		DSN:                  dsn,
		PreferSimpleProtocol: true,
	}), &gorm.Config{
		// Query values can contain bot tokens, so log placeholders instead.
		Logger: gormlogger.New(log.New(os.Stdout, "\r\n", log.LstdFlags), gormlogger.Config{
			SlowThreshold:        500 * time.Millisecond,
			LogLevel:             gormlogger.Warn,
			ParameterizedQueries: true,
		}),
	})
	if err != nil {
		return nil, err
	}
	if schema := config.schema(); schema != "" {
		if err := useSchema(client, schema); err != nil {
			return nil, err
		}
	}
	if config.SmallPool {
		pool, err := client.DB()
		if err != nil {
			return nil, err
		}
		pool.SetMaxOpenConns(2)
		pool.SetMaxIdleConns(1)
		pool.SetConnMaxIdleTime(30 * time.Second)
	}

	return &database{
		client: client,
	}, nil
}

// schema returns the schema named in the URL, or an empty value for the server's default.
func (config Config) schema() string {
	address, err := url.Parse(config.URL)
	if err != nil {
		return ""
	}
	return address.Query().Get("schema")
}

// useSchema creates the schema if needed and fails unless new tables would go into it.
func useSchema(client *gorm.DB, schema string) error {
	var current string
	check := func() error {
		return client.Raw("SELECT COALESCE(current_schema(), '')").Scan(&current).Error
	}
	if err := check(); err != nil {
		return err
	}
	if current == schema {
		return nil
	}
	if err := client.Exec("CREATE SCHEMA IF NOT EXISTS ?", clause.Table{Name: schema}).Error; err != nil {
		return err
	}
	if err := check(); err != nil {
		return err
	}
	if current != schema {
		return fmt.Errorf("database uses schema %q instead of %q", current, schema)
	}
	return nil
}

func (config Config) dsn() (string, error) {
	if config.URL != "" {
		address, err := url.Parse(config.URL)
		if err != nil || (address.Scheme != "postgres" && address.Scheme != "postgresql") {
			// The parse error can contain the password.
			return "", errors.New("database URL must start with postgres:// and percent-encode special characters in the password")
		}
		// These belong to Prisma and Vercel, and are not PostgreSQL settings.
		query := address.Query()
		for _, name := range []string{"supa", "pgbouncer", "connection_limit", "pool_timeout"} {
			query.Del(name)
		}
		// Poolers silently ignore Prisma's schema parameter, which would put tables in public.
		if schema := query.Get("schema"); schema != "" {
			query.Del("schema")
			query.Set("search_path", schema)
		}
		if query.Get("sslmode") == "" {
			query.Set("sslmode", "require")
		}
		address.RawQuery = query.Encode()
		return address.String(), nil
	}
	return fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		config.Host,
		config.Port,
		config.User,
		config.Password,
		config.DBName,
		config.SSLMode,
	), nil
}

func (db *database) DB() *gorm.DB {
	return db.client
}

func (db *database) Close() error {
	sqlDB, err := db.client.DB()
	if err != nil {
		return err
	}

	if err := sqlDB.Close(); err != nil {
		return err
	}

	return nil
}
