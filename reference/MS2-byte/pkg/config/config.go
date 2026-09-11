package config

import (
	"fmt"
	"time"

	"github.com/caarlos0/env/v11"
)

// RunMode 아키텍처 실행 모드
type RunMode string

const (
	RunModeMonolith     RunMode = "monolith"
	RunModeMicroservice RunMode = "microservice"
)

// Config 전체 시스템 설정
type Config struct {
	App      AppConfig      `envPrefix:"APP_"`
	DB       DBConfig       `envPrefix:"DB_"`
	Cache    CacheConfig    `envPrefix:"CACHE_"`
	EventBus EventBusConfig `envPrefix:"EVENTBUS_"`
	Services ServicesConfig `envPrefix:"SVC_"`
}

// AppConfig 기본 앱 및 서버 설정
type AppConfig struct {
	Name         string  `env:"NAME" envDefault:"ms2"`
	Env          string  `env:"ENV" envDefault:"development"`
	Mode         RunMode `env:"MODE" envDefault:"monolith"`
	HTTPPort     int     `env:"HTTP_PORT" envDefault:"8080"`
	GRPCPort     int     `env:"GRPC_PORT" envDefault:"9090"`
	Prefork      bool    `env:"PREFORK" envDefault:"false"`
	ReadTimeout  time.Duration `env:"READ_TIMEOUT" envDefault:"5s"`
	WriteTimeout time.Duration `env:"WRITE_TIMEOUT" envDefault:"10s"`
}

// DBConfig PostgreSQL 및 PgBouncer 설정
type DBConfig struct {
	Host        string        `env:"HOST" envDefault:"127.0.0.1"`
	Port        int           `env:"PORT" envDefault:"5432"` // pgbouncer: 6432 or direct: 5432
	User        string        `env:"USER" envDefault:"postgres"`
	Password    string        `env:"PASSWORD" envDefault:"postgres"`
	DBName      string        `env:"NAME" envDefault:"ms2_db"`
	SSLMode     string        `env:"SSLMODE" envDefault:"disable"`
	MaxConns    int32         `env:"MAX_CONNS" envDefault:"20"`
	MinConns    int32         `env:"MIN_CONNS" envDefault:"5"`
	MaxConnIdle time.Duration `env:"MAX_CONN_IDLE" envDefault:"5m"`
	MaxConnLife time.Duration `env:"MAX_CONN_LIFE" envDefault:"1h"`
}

func (c *DBConfig) DSN() string {
	return fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=%s",
		c.User, c.Password, c.Host, c.Port, c.DBName, c.SSLMode,
	)
}

// CacheConfig Valkey / Redis 및 Rueidis CSC 설정
type CacheConfig struct {
	Addrs       []string      `env:"ADDRS" envSeparator:"," envDefault:"127.0.0.1:6379"`
	Password    string        `env:"PASSWORD" envDefault:""`
	DB          int           `env:"DB" envDefault:"0"`
	EnableCSC   bool          `env:"ENABLE_CSC" envDefault:"true"`
	L1MaxMemory int64         `env:"L1_MAX_MEMORY" envDefault:"67108864"` // 64MB
	DefaultTTL  time.Duration `env:"DEFAULT_TTL" envDefault:"1h"`
}

// EventBusConfig Redis Streams 설정
type EventBusConfig struct {
	StreamName    string `env:"STREAM_NAME" envDefault:"ms2:events"`
	ConsumerGroup string `env:"CONSUMER_GROUP" envDefault:"ms2_workers"`
	BatchSize     int64  `env:"BATCH_SIZE" envDefault:"10"`
}

// ServicesConfig MSA 모드 시 원격 서비스 엔드포인트 URL
type ServicesConfig struct {
	ProfileURL string `env:"PROFILE_URL" envDefault:"http://127.0.0.1:9091"`
	BillingURL string `env:"BILLING_URL" envDefault:"http://127.0.0.1:9092"`
}

// Load 환경변수를 기반으로 Config 로드
func Load() (*Config, error) {
	cfg := &Config{}
	if err := env.Parse(cfg); err != nil {
		return nil, fmt.Errorf("failed to parse environment variables: %w", err)
	}
	return cfg, nil
}
