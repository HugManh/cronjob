package configs

import (
	"errors"
	"net/url"
	"strings"
	"sync"

	"github.com/HugManh/cronjob/pkg/logger"
	"github.com/spf13/viper"
)

type Config struct {
	ServiceName string `mapstructure:"SERVICE_NAME"`

	ServerHost string `mapstructure:"SERVER_HOST"`
	ServerPort uint16 `mapstructure:"SERVER_PORT"`
	Env        string `mapstructure:"ENVIRONMENT"`

	LogLevel string `mapstructure:"LOG_LEVEL"`
	LogDir   string `mapstructure:"LOG_DIR"`

	// DatabaseURL takes precedence over the separate DB_* values.
	DatabaseURL string `mapstructure:"DATABASE_URL"`
	PostgresURL string `mapstructure:"POSTGRES_URL"`

	DBEngine  string `mapstructure:"DB_ENGINE"`
	DBHost    string `mapstructure:"DB_HOST"`
	DBPort    uint16 `mapstructure:"DB_PORT"`
	DBUser    string `mapstructure:"DB_USER"`
	DBPass    string `mapstructure:"DB_PASSWORD"`
	DBName    string `mapstructure:"DB_NAME"`
	DBSSLMode string `mapstructure:"DB_SSLMODE"`

	TelegramBotToken string `mapstructure:"TELEGRAM_BOT_TOKEN"`
	TelegramChatID   string `mapstructure:"TELEGRAM_CHAT_ID"`

	AdminUsername string `mapstructure:"ADMIN_USERNAME"`
	AdminPassword string `mapstructure:"ADMIN_PASSWORD"`
	// AdminPassword2 is an optional second password for the same login.
	AdminPassword2 string `mapstructure:"ADMIN_PASSWORD_2"`
	// AppSecret signs login sessions and Telegram webhook secrets.
	AppSecret  string `mapstructure:"APP_SECRET"`
	CronSecret string `mapstructure:"CRON_SECRET"`
	// AppURL is the public HTTPS address Telegram delivers webhooks to.
	AppURL string `mapstructure:"APP_URL"`

	Vercel              string `mapstructure:"VERCEL"`
	VercelEnv           string `mapstructure:"VERCEL_ENV"`
	VercelDeploymentID  string `mapstructure:"VERCEL_DEPLOYMENT_ID"`
	VercelProductionURL string `mapstructure:"VERCEL_PROJECT_PRODUCTION_URL"`
	VercelCommit        string `mapstructure:"VERCEL_GIT_COMMIT_SHA"`
	VercelPort          uint16 `mapstructure:"PORT"`
}

// Serverless reports whether instances are short-lived, so background jobs
// must be started by requests from outside the process.
func (c *Config) Serverless() bool {
	return c.Vercel == "1"
}

// Version returns the deployed commit, or an empty value when it is unknown.
func (c *Config) Version() string {
	return c.VercelCommit[:min(len(c.VercelCommit), 7)]
}

// AuthEnabled reports whether the web interface and API require a login.
func (c *Config) AuthEnabled() bool {
	return c.AdminPassword != ""
}

// Validate rejects configurations that would expose the application.
func (c *Config) Validate() error {
	var problems []error
	if c.Serverless() && c.AdminPassword == "" {
		problems = append(problems, errors.New("ADMIN_PASSWORD is required"))
	}
	if c.AdminPassword2 != "" {
		if c.AdminPassword == "" {
			problems = append(problems, errors.New("ADMIN_PASSWORD is required when ADMIN_PASSWORD_2 is set"))
		}
		if len(c.AdminPassword2) < 8 {
			problems = append(problems, errors.New("ADMIN_PASSWORD_2 must have at least 8 characters"))
		}
	}
	if c.AuthEnabled() {
		if len(c.AdminPassword) < 12 {
			problems = append(problems, errors.New("ADMIN_PASSWORD must have at least 12 characters"))
		}
		if len(c.AppSecret) < 32 {
			problems = append(problems, errors.New("APP_SECRET must have at least 32 characters"))
		}
	}
	if c.Serverless() {
		if len(c.CronSecret) < 32 {
			problems = append(problems, errors.New("CRON_SECRET must have at least 32 characters"))
		}
		if c.DatabaseURL == "" {
			problems = append(problems, errors.New("DATABASE_URL or POSTGRES_URL is required"))
		}
		if address, err := url.Parse(c.AppURL); err != nil || address.Scheme != "https" || address.Host == "" {
			problems = append(problems, errors.New("APP_URL must be a public https address"))
		}
	}
	return errors.Join(problems...)
}

var (
	cfg  *Config
	once sync.Once
)

func Load() *Config {
	once.Do(func() {
		v := viper.New()
		v.SetConfigName(".env")
		v.SetConfigType("env")
		v.AddConfigPath(".")
		v.AutomaticEnv()

		setDefaults(v)

		if err := v.ReadInConfig(); err != nil {
			if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
				logger.Fatalf("failed to read config file: %v", err)
			}
		}

		config := &Config{}
		if err := v.Unmarshal(config); err != nil {
			logger.Fatalf("failed to unmarshal config: %v", err)
		}

		config.normalize()
		cfg = config
	})

	return cfg
}

func LoadConfig() *Config {
	return Load()
}

func (c *Config) normalize() {
	c.ServiceName = strings.TrimSpace(c.ServiceName)
	c.ServerHost = strings.TrimSpace(c.ServerHost)
	c.Env = strings.ToLower(strings.TrimSpace(c.Env))
	c.LogLevel = strings.ToLower(strings.TrimSpace(c.LogLevel))
	c.LogDir = strings.TrimSpace(c.LogDir)
	c.DBEngine = strings.ToLower(strings.TrimSpace(c.DBEngine))
	c.DBHost = strings.TrimSpace(c.DBHost)
	c.DBUser = strings.TrimSpace(c.DBUser)
	c.DBPass = strings.TrimSpace(c.DBPass)
	c.DBName = strings.TrimSpace(c.DBName)
	c.DBSSLMode = strings.ToLower(strings.TrimSpace(c.DBSSLMode))
	c.TelegramBotToken = strings.TrimSpace(c.TelegramBotToken)
	c.TelegramChatID = strings.TrimSpace(c.TelegramChatID)
	c.AdminUsername = strings.TrimSpace(c.AdminUsername)
	c.AdminPassword = strings.TrimSpace(c.AdminPassword)
	c.AdminPassword2 = strings.TrimSpace(c.AdminPassword2)
	c.AppSecret = strings.TrimSpace(c.AppSecret)
	c.CronSecret = strings.TrimSpace(c.CronSecret)
	c.DatabaseURL = strings.TrimSpace(c.DatabaseURL)
	if c.DatabaseURL == "" {
		c.DatabaseURL = strings.TrimSpace(c.PostgresURL)
	}
	c.AppURL = strings.TrimRight(strings.TrimSpace(c.AppURL), "/")
	if c.AppURL == "" && c.VercelProductionURL != "" {
		c.AppURL = "https://" + c.VercelProductionURL
	}
	if c.Serverless() {
		if c.VercelPort != 0 {
			c.ServerPort = c.VercelPort
		}
		if c.Env == "local" {
			c.Env = c.VercelEnv
		}
	}
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("SERVICE_NAME", "cronjob")
	v.SetDefault("SERVER_HOST", "0.0.0.0")
	v.SetDefault("SERVER_PORT", 8080)
	v.SetDefault("ENVIRONMENT", "local")
	v.SetDefault("LOG_LEVEL", "debug")
	v.SetDefault("LOG_DIR", "log")
	v.SetDefault("DB_ENGINE", "postgres")
	v.SetDefault("DB_HOST", "localhost")
	v.SetDefault("DB_PORT", 5432)
	v.SetDefault("DB_USER", "postgres")
	v.SetDefault("DB_PASSWORD", "")
	v.SetDefault("DB_NAME", "postgres")
	v.SetDefault("DB_SSLMODE", "disable")
	v.SetDefault("TELEGRAM_BOT_TOKEN", "")
	v.SetDefault("TELEGRAM_CHAT_ID", "")
	v.SetDefault("ADMIN_USERNAME", "admin")
	for _, key := range []string{
		"DATABASE_URL", "POSTGRES_URL", "ADMIN_PASSWORD", "ADMIN_PASSWORD_2", "APP_SECRET", "CRON_SECRET", "APP_URL",
		"VERCEL", "VERCEL_ENV", "VERCEL_DEPLOYMENT_ID", "VERCEL_GIT_COMMIT_SHA", "VERCEL_PROJECT_PRODUCTION_URL",
	} {
		v.SetDefault(key, "")
	}
	v.SetDefault("PORT", 0)
}
