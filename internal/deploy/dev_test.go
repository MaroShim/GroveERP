package deploy

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestResolveComposeFile_Default(t *testing.T) {
	path, err := ResolveComposeFile("")
	if err != nil {
		t.Fatalf("expected to resolve default compose file, got error: %v", err)
	}
	if filepath.Base(path) != "docker-compose.yml" {
		t.Errorf("expected docker-compose.yml, got %s", path)
	}
}

func TestResolveComposeFile_CustomExisting(t *testing.T) {
	tmp, err := os.CreateTemp("", "docker-compose-*.yml")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmp.Name())
	_ = tmp.Close()

	resolved, err := ResolveComposeFile(tmp.Name())
	if err != nil {
		t.Fatalf("expected to resolve existing custom file, got error: %v", err)
	}
	if resolved != tmp.Name() {
		t.Errorf("expected %s, got %s", tmp.Name(), resolved)
	}
}

func TestResolveComposeFile_NonExistent(t *testing.T) {
	_, err := ResolveComposeFile("non_existent_compose_file.yml")
	if err == nil {
		t.Fatal("expected error for non-existent compose file, got nil")
	}
}

func TestWaitForReadiness(t *testing.T) {
	ctx := context.Background()
	if err := WaitForReadiness(ctx, 100*time.Millisecond); err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := WaitForReadiness(canceledCtx, 100*time.Millisecond); err == nil {
		t.Fatal("expected error for canceled context, got nil")
	}
}
