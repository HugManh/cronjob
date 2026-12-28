package configs

import (
	"strings"
	"testing"
)

func TestValidateRequiresLoginOnVercel(t *testing.T) {
	complete := Config{
		Vercel: "1", AdminPassword: "long enough password", AppSecret: strings.Repeat("a", 32),
		CronSecret: strings.Repeat("c", 32), PostgresURL: "postgres://user@host/db", VercelProductionURL: "dino.vercel.app",
	}
	complete.normalize()
	if err := complete.Validate(); err != nil {
		t.Fatal(err)
	}
	if complete.AppURL != "https://dino.vercel.app" {
		t.Fatalf("unexpected address: %s", complete.AppURL)
	}
	for name, change := range map[string]func(*Config){
		"ADMIN_PASSWORD":   func(c *Config) { c.AdminPassword = "" },
		"ADMIN_PASSWORD_2": func(c *Config) { c.AdminPassword2 = "short" },
		"APP_SECRET":       func(c *Config) { c.AppSecret = "short" },
		"CRON_SECRET":      func(c *Config) { c.CronSecret = "" },
		"DATABASE_URL":     func(c *Config) { c.DatabaseURL = "" },
		"APP_URL":          func(c *Config) { c.AppURL = "http://dino.example" },
	} {
		config := complete
		change(&config)
		if err := config.Validate(); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := (&Config{AdminPassword2: "eight888"}).Validate(); err == nil {
		t.Error("a second password alone would leave the login disabled")
	}
	if err := (&Config{}).Validate(); err != nil {
		t.Errorf("local use without a login: %v", err)
	}
}
