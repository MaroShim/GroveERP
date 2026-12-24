package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Local lifecycle management (start / stop / restart / status).
//
// Scope: local development and demo convenience only. Production deployments
// are managed by Nomad (see doc/LOCAL_LIFECYCLE_CLI.ko.md).

const (
	// Exit codes shared with scripts (systemctl-compatible where sensible).
	exitAlreadyRunning = 2
	exitNotRunning     = 3

	stopGracePeriod  = 10 * time.Second // matches gateway graceful shutdown (Invariant 10)
	startWaitTimeout = 10 * time.Second
	pollInterval     = 100 * time.Millisecond
	defaultHTTPPort  = "8080"
)

// lifecycleState is persisted to the state file while a daemon is running.
type lifecycleState struct {
	PID       int       `json:"pid"`
	Port      string    `json:"port"` // empty when no health endpoint is known
	Args      []string  `json:"args"` // arguments forwarded to "grove run"
	StartedAt time.Time `json:"started_at"`
	LogPath   string    `json:"log_path"`
}

// lifecycleDir resolves $XDG_CACHE_HOME/grove or ~/.cache/grove.
func lifecycleDir() (string, error) {
	if err := lifecycleSupported(); err != nil {
		return "", err
	}
	if base := os.Getenv("XDG_CACHE_HOME"); base != "" {
		return filepath.Join(filepath.Clean(base), "grove"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".cache", "grove"), nil
}

func statePath(dir string) string { return filepath.Join(dir, "grove.pid") }
func logPath(dir string) string   { return filepath.Join(dir, "grove.log") }

// writeState persists state atomically (temp file + rename).
func writeState(dir string, st lifecycleState) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "grove.pid.*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, statePath(dir))
}

// readState returns (nil, nil) when no state file exists.
func readState(dir string) (*lifecycleState, error) {
	data, err := os.ReadFile(statePath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var st lifecycleState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("corrupt state file %s: %w", statePath(dir), err)
	}
	return &st, nil
}

// extractFlag finds "--name v", "-name v", "--name=v" or "-name=v" in args.
func extractFlag(args []string, name string) string {
	for i, a := range args {
		for _, prefix := range []string{"--" + name, "-" + name} {
			if a == prefix && i+1 < len(args) {
				return args[i+1]
			}
			if strings.HasPrefix(a, prefix+"=") {
				return strings.TrimPrefix(a, prefix+"=")
			}
		}
	}
	return ""
}

// healthPort returns the port to probe /livez on, or "" if unknown.
func healthPort(args []string) string {
	if p := extractFlag(args, "port"); p != "" {
		return p
	}
	if strings.EqualFold(extractFlag(args, "mode"), "microservice") {
		return "" // per-service default ports; skip HTTP probe
	}
	return defaultHTTPPort
}

func probeLivez(port string) bool {
	if port == "" {
		return false
	}
	client := &http.Client{Timeout: time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/livez")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode == http.StatusOK
}

// isGroveProcess guards against PID reuse: the PID must be alive and its
// command line must still be a grove binary.
func isGroveProcess(pid int) bool {
	if pid <= 0 || !processAlive(pid) {
		return false
	}
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "command=").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "grove")
}

func waitForExit(pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return true
		}
		time.Sleep(pollInterval)
	}
	return !processAlive(pid)
}

func fatalf(code int, format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(code)
}

// loadRunning returns the state if a live grove daemon exists. Stale state
// files are removed with a visible message.
func loadRunning(dir string) (*lifecycleState, error) {
	st, err := readState(dir)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, nil
	}
	if !isGroveProcess(st.PID) {
		fmt.Fprintf(os.Stderr, "[Grove] Removing stale state file (pid %d is not a running grove process)\n", st.PID)
		if err := os.Remove(statePath(dir)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return nil, nil
	}
	return st, nil
}

func handleStartCli(args []string) {
	dir, err := lifecycleDir()
	if err != nil {
		fatalf(1, "Error: %v", err)
	}
	if err := startDaemon(dir, args); err != nil {
		var ar *alreadyRunningError
		if errors.As(err, &ar) {
			fatalf(exitAlreadyRunning, "%v", err)
		}
		fatalf(1, "Error: %v", err)
	}
}

type alreadyRunningError struct{ pid int }

func (e *alreadyRunningError) Error() string {
	return fmt.Sprintf("Grove is already running (pid %d). Use 'grove restart' or 'grove stop'.", e.pid)
}

func startDaemon(dir string, args []string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if st, err := loadRunning(dir); err != nil {
		return err
	} else if st != nil {
		return &alreadyRunningError{pid: st.PID}
	}

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	lp := logPath(dir)
	logFile, err := os.OpenFile(lp, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer logFile.Close()

	cmd := exec.Command(exe, append([]string{"run"}, args...)...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = detachedSysProcAttr()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start grove: %w", err)
	}

	st := lifecycleState{
		PID:       cmd.Process.Pid,
		Port:      healthPort(args),
		Args:      args,
		StartedAt: time.Now(),
		LogPath:   lp,
	}
	if err := writeState(dir, st); err != nil {
		_ = cmd.Process.Kill()
		return fmt.Errorf("write state: %w", err)
	}

	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	deadline := time.Now().Add(startWaitTimeout)
	for time.Now().Before(deadline) {
		select {
		case werr := <-exited:
			_ = os.Remove(statePath(dir))
			return fmt.Errorf("grove exited during startup (%v); see %s", werr, lp)
		default:
		}
		if st.Port == "" || probeLivez(st.Port) {
			fmt.Printf("[Grove] Started (pid %d)\n  log: %s\n", st.PID, lp)
			if st.Port != "" {
				fmt.Printf("  dashboard: http://localhost:%s/dashboard\n", st.Port)
			}
			return nil
		}
		time.Sleep(pollInterval)
	}
	return fmt.Errorf("grove did not become healthy within %s; see %s", startWaitTimeout, lp)
}

func handleStopCli(_ []string) {
	dir, err := lifecycleDir()
	if err != nil {
		fatalf(1, "Error: %v", err)
	}
	if _, err := stopDaemon(dir); err != nil {
		fatalf(1, "Error: %v", err)
	}
}

// stopDaemon returns the stopped daemon's state (nil if it was not running).
func stopDaemon(dir string) (*lifecycleState, error) {
	st, err := loadRunning(dir)
	if err != nil {
		return nil, err
	}
	if st == nil {
		fmt.Println("[Grove] Not running")
		return nil, nil
	}
	if err := signalTerm(st.PID); err != nil {
		return nil, fmt.Errorf("send SIGTERM to pid %d: %w", st.PID, err)
	}
	if !waitForExit(st.PID, stopGracePeriod) {
		fmt.Fprintf(os.Stderr, "[Grove] pid %d did not exit within %s, sending SIGKILL\n", st.PID, stopGracePeriod)
		if err := signalKill(st.PID); err != nil {
			return nil, fmt.Errorf("send SIGKILL to pid %d: %w", st.PID, err)
		}
		if !waitForExit(st.PID, 2*time.Second) {
			return nil, fmt.Errorf("pid %d still alive after SIGKILL", st.PID)
		}
	}
	if err := os.Remove(statePath(dir)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	fmt.Printf("[Grove] Stopped (pid %d)\n", st.PID)
	return st, nil
}

func handleRestartCli(args []string) {
	dir, err := lifecycleDir()
	if err != nil {
		fatalf(1, "Error: %v", err)
	}
	prev, err := stopDaemon(dir)
	if err != nil {
		fatalf(1, "Error: %v", err)
	}
	// Reuse previous arguments unless new ones are given.
	if len(args) == 0 && prev != nil {
		args = prev.Args
	}
	if err := startDaemon(dir, args); err != nil {
		fatalf(1, "Error: %v", err)
	}
}

func handleStatusCli(_ []string) {
	dir, err := lifecycleDir()
	if err != nil {
		fatalf(1, "Error: %v", err)
	}
	st, err := loadRunning(dir)
	if err != nil {
		fatalf(1, "Error: %v", err)
	}
	if st == nil {
		fmt.Println("[Grove] Not running")
		os.Exit(exitNotRunning)
	}
	health := "unknown (no HTTP probe for this mode)"
	if st.Port != "" {
		if probeLivez(st.Port) {
			health = "healthy (/livez 200)"
		} else {
			health = "unhealthy (/livez unreachable)"
		}
	}
	fmt.Printf("[Grove] Running\n  pid:     %d\n  uptime:  %s\n  health:  %s\n  args:    %s\n  log:     %s\n",
		st.PID, time.Since(st.StartedAt).Round(time.Second), health, strings.Join(st.Args, " "), st.LogPath)
}
