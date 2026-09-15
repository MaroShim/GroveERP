package ipc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultPort(t *testing.T) {
	tests := []struct {
		service string
		want    string
	}{
		{"product", "8881"},
		{"inventory", "8882"},
		{"order", "8883"},
		{"billing", "8884"},
		{"gateway", "8080"},
		{"unknown", "8880"},
	}

	for _, tc := range tests {
		got := DefaultPort(tc.service)
		if got != tc.want {
			t.Errorf("DefaultPort(%q) = %q, want %q", tc.service, got, tc.want)
		}
	}
}

func TestDefaultSocketPath(t *testing.T) {
	tmpDir := t.TempDir()

	p := DefaultSocketPath("product", tmpDir)
	expected := filepath.Join(tmpDir, "grove-product.sock")
	if p != expected {
		t.Errorf("expected %q, got %q", expected, p)
	}
}

func TestResolveTransport(t *testing.T) {
	// 1. Explicit flag
	if got := ResolveTransport(TransportUDS, false); got != TransportUDS {
		t.Errorf("expected %s, got %s", TransportUDS, got)
	}
	if got := ResolveTransport(TransportShmIPC, false); got != TransportShmIPC {
		t.Errorf("expected %s, got %s", TransportShmIPC, got)
	}
	if got := ResolveTransport(TransportTCP, false); got != TransportTCP {
		t.Errorf("expected %s, got %s", TransportTCP, got)
	}

	// 2. EnableShm flag overrides
	if got := ResolveTransport(TransportTCP, true); got != TransportShmIPC {
		t.Errorf("expected %s, got %s", TransportShmIPC, got)
	}

	// 3. Env var fallback
	t.Setenv("GROVE_IPC_TRANSPORT", "uds")
	if got := ResolveTransport("", false); got != TransportUDS {
		t.Errorf("expected %s, got %s", TransportUDS, got)
	}

	t.Setenv("GROVE_ENABLE_SHMIPC", "1")
	if got := ResolveTransport("", false); got != TransportShmIPC {
		t.Errorf("expected %s, got %s", TransportShmIPC, got)
	}
}

func TestConfigureServerFallback(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. TCP Server configuration
	resTCP, err := ConfigureServer(ServerConfig{
		ServiceName: "product",
		TCPPort:     "8881",
		Transport:   TransportTCP,
	})
	if err != nil {
		t.Fatalf("unexpected error configuring TCP server: %v", err)
	}
	if resTCP.Transport != TransportTCP {
		t.Errorf("expected TransportTCP, got %v", resTCP.Transport)
	}
	if len(resTCP.Options) == 0 {
		t.Error("expected non-empty kitex server options")
	}

	// 2. UDS Server configuration
	resUDS, err := ConfigureServer(ServerConfig{
		ServiceName: "product",
		Transport:   TransportUDS,
		SocketDir:   tmpDir,
	})
	if err != nil {
		t.Fatalf("unexpected error configuring UDS server: %v", err)
	}
	if resUDS.Transport != TransportUDS {
		t.Errorf("expected TransportUDS, got %v", resUDS.Transport)
	}
	if len(resUDS.Options) == 0 {
		t.Error("expected non-empty kitex server options for UDS")
	}

	// 3. ShmIPC configuration - on non-Linux should degrade gracefully to UDS
	resShm, err := ConfigureServer(ServerConfig{
		ServiceName: "product",
		Transport:   TransportShmIPC,
		SocketDir:   tmpDir,
	})
	if err != nil {
		t.Fatalf("unexpected error configuring ShmIPC server: %v", err)
	}
	if !IsShmSupported() {
		if resShm.Transport != TransportUDS {
			t.Errorf("expected non-linux fallback to TransportUDS, got %v", resShm.Transport)
		}
	} else {
		if resShm.Transport != TransportShmIPC {
			t.Errorf("expected linux TransportShmIPC, got %v", resShm.Transport)
		}
	}

	// Verify cleanup removes socket if it was created
	sockFile := resUDS.Endpoint
	if err := os.WriteFile(sockFile, []byte("dummy"), 0644); err != nil {
		t.Fatalf("failed to create dummy socket file: %v", err)
	}
	resUDS.Cleanup()
	if _, err := os.Stat(sockFile); !os.IsNotExist(err) {
		t.Errorf("expected socket file %s to be removed by cleanup hook", sockFile)
	}
}

func TestConfigureClientFallback(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. TCP Client configuration
	resTCP, err := ConfigureClient(ClientConfig{
		ServiceName:     "order",
		DefaultHostPort: "127.0.0.1:8883",
		Transport:       TransportTCP,
	})
	if err != nil {
		t.Fatalf("unexpected error configuring TCP client: %v", err)
	}
	if resTCP.Transport != TransportTCP {
		t.Errorf("expected TransportTCP, got %v", resTCP.Transport)
	}
	if len(resTCP.Options) == 0 {
		t.Error("expected non-empty client options for TCP")
	}

	// 2. UDS Client configuration
	resUDS, err := ConfigureClient(ClientConfig{
		ServiceName: "order",
		Transport:   TransportUDS,
		SocketDir:   tmpDir,
	})
	if err != nil {
		t.Fatalf("unexpected error configuring UDS client: %v", err)
	}
	if resUDS.Transport != TransportUDS {
		t.Errorf("expected TransportUDS, got %v", resUDS.Transport)
	}

	// 3. ShmIPC Client configuration
	resShm, err := ConfigureClient(ClientConfig{
		ServiceName: "order",
		Transport:   TransportShmIPC,
		SocketDir:   tmpDir,
	})
	if err != nil {
		t.Fatalf("unexpected error configuring ShmIPC client: %v", err)
	}
	if !IsShmSupported() {
		if resShm.Transport != TransportUDS {
			t.Errorf("expected fallback to TransportUDS on non-linux, got %v", resShm.Transport)
		}
	}
}
