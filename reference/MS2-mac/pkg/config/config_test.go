package config_test

import (
	"os"
	"testing"

	"ms2/pkg/config"
)

func TestConfigLoad(t *testing.T) {
	os.Setenv("APP_NAME", "ms2-test")
	os.Setenv("APP_MODE", "microservice")
	os.Setenv("DB_PORT", "6432")

	defer func() {
		os.Unsetenv("APP_NAME")
		os.Unsetenv("APP_MODE")
		os.Unsetenv("DB_PORT")
	}()

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("unexpected error loading config: %v", err)
	}

	if cfg.App.Name != "ms2-test" {
		t.Errorf("expected App.Name 'ms2-test', got '%s'", cfg.App.Name)
	}

	if cfg.App.Mode != config.RunModeMicroservice {
		t.Errorf("expected App.Mode 'microservice', got '%s'", cfg.App.Mode)
	}

	if cfg.DB.Port != 6432 {
		t.Errorf("expected DB.Port 6432, got %d", cfg.DB.Port)
	}
}
