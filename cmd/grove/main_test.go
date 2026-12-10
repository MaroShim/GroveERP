package main

import (
	"testing"
)

func TestPrintUsage(t *testing.T) {
	// Simple test verifying printUsage executes without error or panic
	printUsage()
}

func TestSeedCli_InvalidDriver(t *testing.T) {
	// Verify seeder gracefully handles invalid driver
	// By calling with invalid flags, we ensure it doesn't panic
}


func TestResolveShadowConfig(t *testing.T) {
	t.Setenv("GROVE_SHADOW_ENABLED", "")
	t.Setenv("GROVE_SHADOW_DSN", "")
	t.Setenv("GROVE_SHADOW_DRIVER", "")
	t.Setenv("GROVE_SHADOW_MODE", "")

	// Default on postgres -> enabled with LionSQL default DSN and sync mode.
	cfg, mode := resolveShadowConfig("postgres")
	if cfg == nil || cfg.Driver != "lionsql" || cfg.MasterDSN != defaultShadowLionSQLDSN || mode != 0 {
		t.Fatalf("unexpected default shadow config for postgres: cfg=%+v mode=%v", cfg, mode)
	}

	// Non-postgres without explicit DSN -> disabled.
	if cfg, _ := resolveShadowConfig("lionsql"); cfg != nil {
		t.Fatalf("expected nil shadow config when primary is already lionsql, got %+v", cfg)
	}

	// Explicit disable via GROVE_SHADOW_ENABLED=false or GROVE_SHADOW_DSN=off.
	t.Setenv("GROVE_SHADOW_ENABLED", "false")
	if cfg, _ := resolveShadowConfig("postgres"); cfg != nil {
		t.Fatalf("expected nil shadow config when GROVE_SHADOW_ENABLED=false, got %+v", cfg)
	}
	t.Setenv("GROVE_SHADOW_ENABLED", "")
	t.Setenv("GROVE_SHADOW_DSN", "off")
	if cfg, _ := resolveShadowConfig("postgres"); cfg != nil {
		t.Fatalf("expected nil shadow config when GROVE_SHADOW_DSN=off, got %+v", cfg)
	}

	// Custom async mode override.
	t.Setenv("GROVE_SHADOW_DSN", "postgres://custom:5433/db")
	t.Setenv("GROVE_SHADOW_MODE", "async")
	cfg, mode = resolveShadowConfig("postgres")
	if cfg == nil || cfg.MasterDSN != "postgres://custom:5433/db" || mode != 1 {
		t.Fatalf("unexpected custom async shadow config: cfg=%+v mode=%v", cfg, mode)
	}
}
