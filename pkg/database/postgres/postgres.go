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
	if config.SmallPool {
		pool, err := client.DB()
		if err != nil {
			return nil, err
		}
		pool.SetMaxOpenConns(4)
		pool.SetMaxIdleConns(1)
		pool.SetConnMaxIdleTime(30 * time.Second)
	}

	return &database{
		client: client,
	}, nil
}

func (config Config) dsn() (string, error) {
	if config.URL != "" {
		address, err := url.Parse(config.URL)
		if err != nil || (address.Scheme != "postgres" && address.Scheme != "postgresql") {
			// The parse error can contain the password.
			return "", errors.New("database URL must start with postgres:// and percent-encode special characters in the password")
		}
		// Vercel's Supabase integration adds parameters that PostgreSQL rejects.
		query := address.Query()
		query.Del("supa")
		query.Del("pgbouncer")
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
