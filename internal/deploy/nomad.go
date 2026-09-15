package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// DeployConfig defines the deployment parameters for Grove.
type DeployConfig struct {
	Env       string
	Mode      string
	HCLPath   string
	NomadAddr string
	DryRun    bool
}

// DeployResult reports the execution outcome of a deployment.
type DeployResult struct {
	JobName     string   `json:"job_name"`
	Datacenters []string `json:"datacenters"`
	TaskGroups  []string `json:"task_groups"`
	HCLPath     string   `json:"hcl_path"`
	Status      string   `json:"status"`
	Output      string   `json:"output"`
}

var (
	jobNameRegex  = regexp.MustCompile(`(?m)^\s*job\s+"([^"]+)"`)
	dcRegex       = regexp.MustCompile(`(?m)^\s*datacenters\s*=\s*\[([^\]]+)\]`)
	taskGroupRegex = regexp.MustCompile(`(?m)^\s*group\s+"([^"]+)"`)
)

// ResolveHCLPath determines the path to the Nomad HCL job specification.
func ResolveHCLPath(customPath, mode string) (string, error) {
	if customPath != "" {
		clean := filepath.Clean(customPath)
		if _, err := os.Stat(clean); err != nil {
			return "", fmt.Errorf("specified HCL file not found: %w", err)
		}
		return clean, nil
	}

	mode = strings.ToLower(strings.TrimSpace(mode))
	var filename string
	if mode == "microservice" || mode == "microservices" {
		filename = "grove-microservices.nomad.hcl"
	} else {
		filename = "grove-monolith.nomad.hcl"
	}

	candidates := []string{
		filepath.Join("deploy", "nomad", filename),
		filepath.Join("..", "deploy", "nomad", filename),
		filepath.Join("..", "..", "deploy", "nomad", filename),
	}

	for _, p := range candidates {
		clean := filepath.Clean(p)
		if _, err := os.Stat(clean); err == nil {
			return clean, nil
		}
	}

	return "", fmt.Errorf("nomad HCL template not found for mode '%s' (looked for %s)", mode, filename)
}

// ParseHCLMetadata extracts key job properties from HCL file content.
func ParseHCLMetadata(hclContent string) (jobName string, dcs []string, groups []string) {
	if m := jobNameRegex.FindStringSubmatch(hclContent); len(m) > 1 {
		jobName = m[1]
	}

	if m := dcRegex.FindStringSubmatch(hclContent); len(m) > 1 {
		parts := strings.Split(m[1], ",")
		for _, p := range parts {
			clean := strings.Trim(strings.TrimSpace(p), `"'`)
			if clean != "" {
				dcs = append(dcs, clean)
			}
		}
	}

	matches := taskGroupRegex.FindAllStringSubmatch(hclContent, -1)
	for _, m := range matches {
		if len(m) > 1 {
			groups = append(groups, m[1])
		}
	}

	return jobName, dcs, groups
}

// DeployJob performs validation and deployment of a Grove service to Nomad.
func DeployJob(ctx context.Context, cfg DeployConfig) (*DeployResult, error) {
	hclPath, err := ResolveHCLPath(cfg.HCLPath, cfg.Mode)
	if err != nil {
		return nil, err
	}

	contentBytes, err := os.ReadFile(hclPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read HCL file: %w", err)
	}
	hclContent := string(contentBytes)

	jobName, dcs, groups := ParseHCLMetadata(hclContent)
	if jobName == "" {
		return nil, fmt.Errorf("invalid HCL: no 'job \"<name>\"' declaration found in %s", hclPath)
	}

	res := &DeployResult{
		JobName:     jobName,
		Datacenters: dcs,
		TaskGroups:  groups,
		HCLPath:     hclPath,
	}

	if cfg.DryRun {
		res.Status = "DRY_RUN_PASSED"
		res.Output = fmt.Sprintf("Validation OK: Job '%s' targets datacenters %v with task groups %v",
			jobName, dcs, groups)
		return res, nil
	}

	nomadAddr := cfg.NomadAddr
	if nomadAddr == "" {
		nomadAddr = os.Getenv("NOMAD_ADDR")
	}
	if nomadAddr == "" {
		nomadAddr = "http://localhost:4646"
	}

	// 1. Try nomad CLI if available (execve safety - Rule 3)
	if _, err := exec.LookPath("nomad"); err == nil {
		cmd := exec.CommandContext(ctx, "nomad", "job", "run", "-address="+nomadAddr, hclPath)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if runErr := cmd.Run(); runErr == nil {
			res.Status = "DEPLOYED_VIA_CLI"
			res.Output = stdout.String()
			return res, nil
		}
	}

	// 2. Fallback to Nomad HTTP API (/v1/jobs/parse -> /v1/jobs)
	client := &http.Client{Timeout: 10 * time.Second}
	parseURL := fmt.Sprintf("%s/v1/jobs/parse", strings.TrimRight(nomadAddr, "/"))
	parseReqBody, err := json.Marshal(map[string]interface{}{
		"JobHCL":    hclContent,
		"Canonical": true,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to serialize parse request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, parseURL, bytes.NewReader(parseReqBody))
	if err != nil {
		return nil, fmt.Errorf("failed to build HTTP request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		res.Status = "NOMAD_OFFLINE"
		res.Output = fmt.Sprintf("Nomad agent not reachable at %s. (Job spec validated successfully: %s with %d task groups)",
			nomadAddr, jobName, len(groups))
		return res, fmt.Errorf("nomad agent unreachable at %s: %w", nomadAddr, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		var errResp map[string]interface{}
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		return nil, fmt.Errorf("nomad HCL parse failed with status %d: %v", resp.StatusCode, errResp)
	}

	var parsedJob map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&parsedJob); err != nil {
		return nil, fmt.Errorf("failed to decode parsed nomad job: %w", err)
	}

	// Submit parsed job to /v1/jobs
	submitURL := fmt.Sprintf("%s/v1/jobs", strings.TrimRight(nomadAddr, "/"))
	submitReqBody, err := json.Marshal(map[string]interface{}{
		"Job": parsedJob,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to serialize submit payload: %w", err)
	}

	submitReq, err := http.NewRequestWithContext(ctx, http.MethodPost, submitURL, bytes.NewReader(submitReqBody))
	if err != nil {
		return nil, fmt.Errorf("failed to build submit request: %w", err)
	}
	submitReq.Header.Set("Content-Type", "application/json")

	submitResp, err := client.Do(submitReq)
	if err != nil {
		return nil, fmt.Errorf("failed to submit job to nomad: %w", err)
	}
	defer submitResp.Body.Close()

	if submitResp.StatusCode >= 400 {
		return nil, fmt.Errorf("nomad job submission returned status %d", submitResp.StatusCode)
	}

	res.Status = "DEPLOYED_VIA_API"
	res.Output = fmt.Sprintf("Job '%s' successfully submitted to Nomad cluster at %s", jobName, nomadAddr)
	return res, nil
}
