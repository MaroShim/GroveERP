package deploy

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestParseHCLMetadata(t *testing.T) {
	hcl := `
job "grove-sample" {
  datacenters = ["dc1", "dc2"]
  type        = "service"

  group "web" {
    count = 2
  }

  group "worker" {
    count = 1
  }
}
`
	jobName, dcs, groups := ParseHCLMetadata(hcl)
	if jobName != "grove-sample" {
		t.Fatalf("expected jobName 'grove-sample', got '%s'", jobName)
	}
	if len(dcs) != 2 || dcs[0] != "dc1" || dcs[1] != "dc2" {
		t.Fatalf("unexpected dcs: %v", dcs)
	}
	if len(groups) != 2 || groups[0] != "web" || groups[1] != "worker" {
		t.Fatalf("unexpected groups: %v", groups)
	}
}

func TestResolveHCLPath(t *testing.T) {
	// 1. Monolith
	monoPath, err := ResolveHCLPath("", "monolith")
	if err != nil {
		t.Fatalf("ResolveHCLPath for monolith failed: %v", err)
	}
	if !filepath.IsAbs(monoPath) && filepath.Base(monoPath) != "grove-monolith.nomad.hcl" {
		t.Fatalf("unexpected monoPath: %s", monoPath)
	}

	// 2. Microservice
	msPath, err := ResolveHCLPath("", "microservice")
	if err != nil {
		t.Fatalf("ResolveHCLPath for microservice failed: %v", err)
	}
	if filepath.Base(msPath) != "grove-microservices.nomad.hcl" {
		t.Fatalf("unexpected msPath: %s", msPath)
	}

	// 3. Custom existing file
	customPath, err := ResolveHCLPath(monoPath, "")
	if err != nil || customPath != monoPath {
		t.Fatalf("unexpected customPath: %s, err: %v", customPath, err)
	}

	// 4. Non-existent file
	_, err = ResolveHCLPath("non_existent.hcl", "")
	if err == nil {
		t.Fatal("expected error for non-existent file, got nil")
	}
}

func TestDeployJob_DryRun(t *testing.T) {
	ctx := context.Background()

	// Dry run monolith
	resMono, err := DeployJob(ctx, DeployConfig{
		Mode:   "monolith",
		DryRun: true,
	})
	if err != nil {
		t.Fatalf("DeployJob monolith dry-run failed: %v", err)
	}
	if resMono.JobName != "grove-monolith" {
		t.Fatalf("expected job 'grove-monolith', got '%s'", resMono.JobName)
	}
	if resMono.Status != "DRY_RUN_PASSED" {
		t.Fatalf("expected status DRY_RUN_PASSED, got '%s'", resMono.Status)
	}

	// Dry run microservices
	resMS, err := DeployJob(ctx, DeployConfig{
		Mode:   "microservice",
		DryRun: true,
	})
	if err != nil {
		t.Fatalf("DeployJob microservice dry-run failed: %v", err)
	}
	if resMS.JobName != "grove-microservices" {
		t.Fatalf("expected job 'grove-microservices', got '%s'", resMS.JobName)
	}
	if len(resMS.TaskGroups) != 5 {
		t.Fatalf("expected 5 task groups in microservices, got %d (%v)", len(resMS.TaskGroups), resMS.TaskGroups)
	}
}

func TestDeployJob_InvalidHCL(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "invalid-*.nomad.hcl")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpFile.Name())

	_, _ = tmpFile.WriteString("invalid syntax without job")
	_ = tmpFile.Close()

	ctx := context.Background()
	_, err = DeployJob(ctx, DeployConfig{
		HCLPath: tmpFile.Name(),
		DryRun:  true,
	})
	if err == nil {
		t.Fatal("expected error for invalid HCL, got nil")
	}
}
