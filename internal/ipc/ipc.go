package ipc

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/cloudwego/kitex/client"
	kitexserver "github.com/cloudwego/kitex/server"
)

// TransportMode defines the inter-process communication mechanism.
type TransportMode string

const (
	TransportTCP    TransportMode = "tcp"
	TransportUDS    TransportMode = "uds"
	TransportShmIPC TransportMode = "shmipc"
)

const (
	DefaultIPCDir = "/tmp"
)

// ServerConfig configures the Kitex server transport layer.
type ServerConfig struct {
	ServiceName string
	TCPPort     string
	Transport   TransportMode
	EnableShm   bool
	SocketDir   string
}

// ServerTransportResult contains configured server options, the effective transport, endpoint, and cleanup hook.
type ServerTransportResult struct {
	Options   []kitexserver.Option
	Cleanup   func()
	Transport TransportMode
	Endpoint  string
}

// ClientConfig configures the Kitex client transport layer.
type ClientConfig struct {
	ServiceName     string
	DefaultHostPort string // e.g., "127.0.0.1:8881"
	Transport       TransportMode
	EnableShm       bool
	SocketDir       string
}

// ClientTransportResult contains configured client options, the effective transport, and target endpoint.
type ClientTransportResult struct {
	Options   []client.Option
	Transport TransportMode
	Endpoint  string
}

// DefaultPort returns the default TCP port for a known service.
func DefaultPort(serviceName string) string {
	switch strings.ToLower(strings.TrimSpace(serviceName)) {
	case "product":
		return "8881"
	case "inventory":
		return "8882"
	case "order":
		return "8883"
	case "billing":
		return "8884"
	case "gateway":
		return "8080"
	default:
		return "8880"
	}
}

// DefaultSocketPath constructs a clean, defensive path for Unix domain sockets.
func DefaultSocketPath(serviceName, dir string) string {
	if dir == "" {
		dir = os.Getenv("GROVE_IPC_DIR")
	}
	if dir == "" {
		dir = DefaultIPCDir
	}
	cleanedDir := filepath.Clean(dir)
	svc := strings.ToLower(strings.TrimSpace(serviceName))
	return filepath.Join(cleanedDir, fmt.Sprintf("grove-%s.sock", svc))
}

// ResolveTransport determines the effective TransportMode based on flag, env, and OS capabilities.
func ResolveTransport(requested TransportMode, enableShm bool) TransportMode {
	mode := strings.ToLower(strings.TrimSpace(string(requested)))
	if mode == "" {
		envMode := strings.ToLower(strings.TrimSpace(os.Getenv("GROVE_IPC_TRANSPORT")))
		if envMode != "" {
			mode = envMode
		}
	}

	envShm := strings.ToLower(strings.TrimSpace(os.Getenv("GROVE_ENABLE_SHMIPC")))
	if enableShm || envShm == "true" || envShm == "1" {
		mode = string(TransportShmIPC)
	}

	switch TransportMode(mode) {
	case TransportShmIPC:
		return TransportShmIPC
	case TransportUDS:
		return TransportUDS
	default:
		return TransportTCP
	}
}

// IsShmSupported returns whether zero-copy shared memory IPC is supported on the current platform.
func IsShmSupported() bool {
	return isShmSupportedPlatform()
}

// ConfigureServer sets up transport options and listeners for a Kitex microservice server.
func ConfigureServer(cfg ServerConfig) (*ServerTransportResult, error) {
	effectiveTransport := ResolveTransport(cfg.Transport, cfg.EnableShm)
	return configureServerPlatform(cfg, effectiveTransport)
}

// ConfigureClient sets up transport options for Kitex RPC clients.
func ConfigureClient(cfg ClientConfig) (*ClientTransportResult, error) {
	effectiveTransport := ResolveTransport(cfg.Transport, cfg.EnableShm)
	return configureClientPlatform(cfg, effectiveTransport)
}

// cleanSocketFile safely removes an existing socket file to prevent bind address in use errors.
func cleanSocketFile(sockPath string) {
	if _, err := os.Stat(sockPath); err == nil {
		_ = os.Remove(sockPath)
	}
}

// ensureSocketDir ensures the parent directory for socket files exists.
func ensureSocketDir(sockPath string) error {
	dir := filepath.Dir(sockPath)
	return os.MkdirAll(dir, 0755)
}

// ResolveTCPAddress converts a port or host:port string into a valid TCP net.Addr.
func ResolveTCPAddress(portOrAddr string) (net.Addr, error) {
	cleaned := strings.TrimSpace(portOrAddr)
	if !strings.Contains(cleaned, ":") {
		cleaned = ":" + cleaned
	}
	return net.ResolveTCPAddr("tcp", cleaned)
}
