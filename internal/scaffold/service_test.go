package scaffold_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"grove/internal/scaffold"
)

func TestServiceConfig_Validation(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expectError bool
		wantPkg     string
		wantPascal  string
	}{
		{name: "simple", input: "customer", expectError: false, wantPkg: "customer", wantPascal: "Customer"},
		{name: "hyphenated", input: "warehouse-item", expectError: false, wantPkg: "warehouse_item", wantPascal: "WarehouseItem"},
		{name: "underscored", input: "sales_lead", expectError: false, wantPkg: "sales_lead", wantPascal: "SalesLead"},
		{name: "empty", input: "   ", expectError: true},
		{name: "invalid chars", input: "bad@service!", expectError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := scaffold.NewServiceConfig(".", tt.input, false)
			if tt.expectError {
				if err == nil {
					t.Errorf("expected error for input %q, got nil", tt.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.PackageName != tt.wantPkg {
				t.Errorf("expected pkg %q, got %q", tt.wantPkg, cfg.PackageName)
			}
			if cfg.PascalName != tt.wantPascal {
				t.Errorf("expected pascal %q, got %q", tt.wantPascal, cfg.PascalName)
			}
		})
	}
}

func TestServiceConfig_Generate(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "grove-scaffold-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	cfg, err := scaffold.NewServiceConfig(tempDir, "sample-service", false)
	if err != nil {
		t.Fatalf("NewServiceConfig failed: %v", err)
	}

	files, err := cfg.Generate()
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	if len(files) != 4 {
		t.Fatalf("expected 4 generated files, got %d", len(files))
	}

	// Verify Proto
	protoPath := filepath.Join(tempDir, "idl", "proto", "sample_service", "v1", "sample_service.proto")
	protoBytes, err := os.ReadFile(protoPath)
	if err != nil {
		t.Fatalf("failed to read generated proto: %v", err)
	}
	if !strings.Contains(string(protoBytes), "service SampleServiceService") {
		t.Errorf("proto does not contain expected service definition: %s", string(protoBytes))
	}

	// Verify Service
	svcPath := filepath.Join(tempDir, "services", "sample_service", "service.go")
	svcBytes, err := os.ReadFile(svcPath)
	if err != nil {
		t.Fatalf("failed to read generated service: %v", err)
	}
	if !strings.Contains(string(svcBytes), "package sample_service") {
		t.Errorf("service does not contain expected package: %s", string(svcBytes))
	}

	// Verify Module
	modPath := filepath.Join(tempDir, "services", "sample_service", "module.go")
	modBytes, err := os.ReadFile(modPath)
	if err != nil {
		t.Fatalf("failed to read generated module: %v", err)
	}
	if !strings.Contains(string(modBytes), "func NewModule() module.Module") {
		t.Errorf("module does not contain NewModule(): %s", string(modBytes))
	}

	// Verify duplicate generation fails without force
	_, err = cfg.Generate()
	if err == nil {
		t.Errorf("expected error when generating duplicate service without --force, got nil")
	}

	// Verify duplicate succeeds with force
	cfg.Force = true
	_, err = cfg.Generate()
	if err != nil {
		t.Fatalf("expected success with force=true, got %v", err)
	}
}
