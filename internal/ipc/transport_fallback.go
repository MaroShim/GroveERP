//go:build !linux

package ipc

import (
	"fmt"
	"net"
	"os"

	"github.com/cloudwego/kitex/client"
	kitexserver "github.com/cloudwego/kitex/server"
)

func isShmSupportedPlatform() bool {
	return false
}

func configureServerPlatform(cfg ServerConfig, transport TransportMode) (*ServerTransportResult, error) {
	effective := transport
	if effective == TransportShmIPC {
		fmt.Fprintf(os.Stderr, "[Grove IPC] Notice: shmipc-go zero-copy shared memory is only supported on Linux; gracefully falling back to UDS for %s\n", cfg.ServiceName)
		effective = TransportUDS
	}

	switch effective {
	case TransportUDS:
		sockPath := DefaultSocketPath(cfg.ServiceName, cfg.SocketDir)
		if err := ensureSocketDir(sockPath); err != nil {
			return nil, fmt.Errorf("failed to create socket directory: %w", err)
		}
		cleanSocketFile(sockPath)

		addr, err := net.ResolveUnixAddr("unix", sockPath)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve unix addr %s: %w", sockPath, err)
		}

		opts := []kitexserver.Option{
			kitexserver.WithServiceAddr(addr),
		}
		cleanup := func() {
			cleanSocketFile(sockPath)
		}

		return &ServerTransportResult{
			Options:   opts,
			Cleanup:   cleanup,
			Transport: TransportUDS,
			Endpoint:  sockPath,
		}, nil

	default: // TransportTCP
		port := cfg.TCPPort
		if port == "" {
			port = DefaultPort(cfg.ServiceName)
		}
		addr, err := ResolveTCPAddress(port)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve TCP port %s: %w", port, err)
		}

		opts := []kitexserver.Option{
			kitexserver.WithServiceAddr(addr),
		}
		return &ServerTransportResult{
			Options:   opts,
			Cleanup:   func() {},
			Transport: TransportTCP,
			Endpoint:  addr.String(),
		}, nil
	}
}

func configureClientPlatform(cfg ClientConfig, transport TransportMode) (*ClientTransportResult, error) {
	effective := transport
	if effective == TransportShmIPC {
		fmt.Fprintf(os.Stderr, "[Grove IPC] Notice: shmipc-go zero-copy shared memory is only supported on Linux; client gracefully falling back to UDS for %s\n", cfg.ServiceName)
		effective = TransportUDS
	}

	switch effective {
	case TransportUDS:
		sockPath := DefaultSocketPath(cfg.ServiceName, cfg.SocketDir)
		opts := []client.Option{
			client.WithHostPorts(sockPath),
		}
		return &ClientTransportResult{
			Options:   opts,
			Transport: TransportUDS,
			Endpoint:  sockPath,
		}, nil

	default: // TransportTCP
		hostPort := cfg.DefaultHostPort
		if hostPort == "" {
			hostPort = "127.0.0.1:" + DefaultPort(cfg.ServiceName)
		}
		opts := []client.Option{
			client.WithHostPorts(hostPort),
		}
		return &ClientTransportResult{
			Options:   opts,
			Transport: TransportTCP,
			Endpoint:  hostPort,
		}, nil
	}
}
