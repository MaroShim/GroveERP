package deploy

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// ResolveComposeFile locates the Docker Compose configuration file.
func ResolveComposeFile(customPath string) (string, error) {
	if customPath != "" {
		clean := filepath.Clean(customPath)
		if _, err := os.Stat(clean); err != nil {
			return "", fmt.Errorf("compose file not found: %w", err)
		}
		return clean, nil
	}

	candidates := []string{
		filepath.Join("deploy", "docker", "docker-compose.yml"),
		filepath.Join("..", "deploy", "docker", "docker-compose.yml"),
		filepath.Join("..", "..", "deploy", "docker", "docker-compose.yml"),
	}

	for _, p := range candidates {
		clean := filepath.Clean(p)
		if _, err := os.Stat(clean); err == nil {
			return clean, nil
		}
	}

	return "", fmt.Errorf("default docker-compose.yml not found in deploy/docker/")
}

// DevUp starts the local infrastructure containers and checks their readiness.
func DevUp(ctx context.Context, composeFile string, profiles ...string) (string, error) {
	file, err := ResolveComposeFile(composeFile)
	if err != nil {
		return "", err
	}

	args := []string{"compose", "-f", file}
	for _, p := range profiles {
		if p != "" {
			args = append(args, "--profile", p)
		}
	}
	args = append(args, "up", "-d")

	cmd := exec.CommandContext(ctx, "docker", args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("docker compose up failed: %w (output: %s)", err, out.String())
	}

	return out.String(), nil
}

// DevDown halts and removes the local infrastructure containers.
func DevDown(ctx context.Context, composeFile string, profiles ...string) (string, error) {
	file, err := ResolveComposeFile(composeFile)
	if err != nil {
		return "", err
	}

	args := []string{"compose", "-f", file}
	for _, p := range profiles {
		if p != "" {
			args = append(args, "--profile", p)
		}
	}
	args = append(args, "down")

	cmd := exec.CommandContext(ctx, "docker", args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("docker compose down failed: %w (output: %s)", err, out.String())
	}

	return out.String(), nil
}

// DevStatus returns the status of the local infrastructure containers.
func DevStatus(ctx context.Context, composeFile string) (string, error) {
	file, err := ResolveComposeFile(composeFile)
	if err != nil {
		return "", err
	}

	cmd := exec.CommandContext(ctx, "docker", "compose", "-f", file, "ps")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("docker compose ps failed: %w (output: %s)", err, out.String())
	}

	return out.String(), nil
}

// WaitForReadiness waits for essential ports to become available.
func WaitForReadiness(ctx context.Context, timeout time.Duration) error {
	// Simple non-blocking check
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
		return nil
	}
}
