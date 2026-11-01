package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExtractFlag(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		flagName string
		expected string
	}{
		{"Double dash separated", []string{"--port", "9090", "--mode", "monolith"}, "port", "9090"},
		{"Single dash separated", []string{"-port", "9090"}, "port", "9090"},
		{"Double dash equal", []string{"--port=9090"}, "port", "9090"},
		{"Single dash equal", []string{"-port=9090"}, "port", "9090"},
		{"Flag not found", []string{"--mode=monolith"}, "port", ""},
		{"Flag at the end without value", []string{"--port"}, "port", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractFlag(tt.args, tt.flagName)
			if got != tt.expected {
				t.Errorf("extractFlag(%v, %q) = %q; want %q", tt.args, tt.flagName, got, tt.expected)
			}
		})
	}
}

func TestHealthPort(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		expected string
	}{
		{"Default Monolith", []string{}, "8080"},
		{"Explicit Monolith Mode", []string{"--mode=monolith"}, "8080"},
		{"Custom Port", []string{"--port=8888"}, "8888"},
		{"Microservice Mode without Port", []string{"--mode=microservice", "--service=inventory"}, ""},
		{"Microservice Mode with Explicit Port", []string{"--mode=microservice", "--service=inventory", "--port=8882"}, "8882"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := healthPort(tt.args)
			if got != tt.expected {
				t.Errorf("healthPort(%v) = %q; want %q", tt.args, got, tt.expected)
			}
		})
	}
}

func TestStateFileAtomicReadWrite(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. Initial read should return nil, nil
	st, err := readState(tmpDir)
	if err != nil {
		t.Fatalf("unexpected error reading non-existent state: %v", err)
	}
	if st != nil {
		t.Fatalf("expected nil state, got %+v", st)
	}

	// 2. Write state
	now := time.Now().Truncate(time.Second)
	testState := lifecycleState{
		PID:       12345,
		Port:      "8080",
		Args:      []string{"--mode=monolith", "--port=8080"},
		StartedAt: now,
		LogPath:   filepath.Join(tmpDir, "grove.log"),
	}

	if err := writeState(tmpDir, testState); err != nil {
		t.Fatalf("failed to write state: %v", err)
	}

	// 3. Read back and verify fields
	readBack, err := readState(tmpDir)
	if err != nil {
		t.Fatalf("failed to read state: %v", err)
	}
	if readBack == nil {
		t.Fatal("expected state, got nil")
	}

	if readBack.PID != testState.PID {
		t.Errorf("got PID %d, want %d", readBack.PID, testState.PID)
	}
	if readBack.Port != testState.Port {
		t.Errorf("got Port %s, want %s", readBack.Port, testState.Port)
	}
	if readBack.LogPath != testState.LogPath {
		t.Errorf("got LogPath %s, want %s", readBack.LogPath, testState.LogPath)
	}
	if len(readBack.Args) != len(testState.Args) {
		t.Errorf("got Args len %d, want %d", len(readBack.Args), len(testState.Args))
	}
}

func TestLoadRunning_StaleProcessCleanup(t *testing.T) {
	tmpDir := t.TempDir()

	// Fake an impossible PID (e.g. 99999999)
	staleState := lifecycleState{
		PID:       99999999,
		Port:      "8080",
		StartedAt: time.Now(),
	}
	if err := writeState(tmpDir, staleState); err != nil {
		t.Fatalf("failed to write state: %v", err)
	}

	// loadRunning should detect that PID is not running, remove state file, and return nil
	st, err := loadRunning(tmpDir)
	if err != nil {
		t.Fatalf("unexpected error in loadRunning: %v", err)
	}
	if st != nil {
		t.Errorf("expected nil for dead PID, got %+v", st)
	}

	// Verify state file was removed
	if _, err := os.Stat(statePath(tmpDir)); !os.IsNotExist(err) {
		t.Errorf("expected state file to be removed, but stat returned: %v", err)
	}
}

func TestProcessAlive_Self(t *testing.T) {
	selfPID := os.Getpid()
	if !processAlive(selfPID) {
		t.Errorf("processAlive(%d) returned false for current process", selfPID)
	}
	if processAlive(99999999) {
		t.Error("processAlive(99999999) returned true for non-existent process")
	}
}
