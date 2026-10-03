package bootstrap

import (
	"os"
	"strconv"
)

// GlobalConfig holds all application-wide settings.
type GlobalConfig struct {
	Port        string
	DBUrl       string
	ValkeyAddr  string
	AuthSecret  string
	OtelAddr    string
	EnableEmail bool
	SMTPHost    string
	SMTPPort    string
	SMTPUser    string
	SMTPPass    string
	SMTPFrom    string
}

// Config provides access to environment variables.
type Config struct{}

func NewConfig() *Config {
	return &Config{}
}

// Load returns a GlobalConfig populated with defaults and env overrides.
func (c *Config) Load() GlobalConfig {
	return GlobalConfig{
		Port:        c.Get("PORT", "3000"),
		DBUrl:       c.Get("PGBOUNCER_URL", "postgres://user:password@localhost:5432/ms2db?sslmode=disable&statement_cache_capacity=1000"),
		ValkeyAddr:  c.Get("VALKEY_ADDR", "localhost:6379"),
		AuthSecret:  c.Get("AUTH_SECRET", "ms2-secret"),
		OtelAddr:    c.Get("OTEL_EXPORTER_OTLP_ENDPOINT", "localhost:4317"),
		EnableEmail: c.GetBool("ENABLE_EMAIL", true),
		SMTPHost:    c.Get("SMTP_HOST", "localhost"),
		SMTPPort:    c.Get("SMTP_PORT", "1025"),
		SMTPUser:    c.Get("SMTP_USER", ""),
		SMTPPass:    c.Get("SMTP_PASS", ""),
		SMTPFrom:    c.Get("SMTP_FROM", "noreply@example.com"),
	}
}

func (c *Config) Get(key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return defaultValue
}

func (c *Config) GetInt(key string, defaultValue int) int {
	valueStr := c.Get(key, "")
	if valueStr == "" {
		return defaultValue
	}
	value, err := strconv.Atoi(valueStr)
	if err != nil {
		return defaultValue
	}
	return value
}

func (c *Config) GetBool(key string, defaultValue bool) bool {
	valueStr := c.Get(key, "")
	if valueStr == "" {
		return defaultValue
	}
	value, err := strconv.ParseBool(valueStr)
	if err != nil {
		return defaultValue
	}
	return value
}
