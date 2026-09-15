//go:build linux

package ipc

import (
	"fmt"
	"net"
	"os"
	"time"

	"github.com/cloudwego/kitex/client"
	kitexserver "github.com/cloudwego/kitex/server"
	"github.com/cloudwego/shmipc-go"
)

func isShmSupportedPlatform() bool {
	return true
}

type shmStreamDialer struct {
	smgr *shmipc.SessionManager
}

func (d *shmStreamDialer) DialTimeout(network, address string, timeout time.Duration) (net.Conn, error) {
	return d.smgr.GetStream()
}

func configureServerPlatform(cfg ServerConfig, transport TransportMode) (*ServerTransportResult, error) {
	switch transport {
	case TransportShmIPC:
		sockPath := DefaultSocketPath(cfg.ServiceName, cfg.SocketDir)
		if err := ensureSocketDir(sockPath); err != nil {
			return nil, fmt.Errorf("failed to create socket directory: %w", err)
		}
		cleanSocketFile(sockPath)

		ln, err := shmipc.Listen(sockPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[Grove IPC] Warning: failed to initialize shmipc listener (%v); falling back to UDS for %s\n", err, cfg.ServiceName)
			// Fallback to standard UDS
			addr, errUds := net.ResolveUnixAddr("unix", sockPath)
			if errUds != nil {
				return nil, fmt.Errorf("failed to fallback to UDS: %w", errUds)
			}
			opts := []kitexserver.Option{kitexserver.WithServiceAddr(addr)}
			return &ServerTransportResult{
				Options:   opts,
				Cleanup:   func() { cleanSocketFile(sockPath) },
				Transport: TransportUDS,
				Endpoint:  sockPath,
			}, nil
		}

		opts := []kitexserver.Option{
			kitexserver.WithListener(ln),
		}
		cleanup := func() {
			_ = ln.Close()
			cleanSocketFile(sockPath)
		}

		fmt.Printf("[Grove IPC] Linux shmipc-go zero-copy shared memory enabled for %s (socket=%s)\n", cfg.ServiceName, sockPath)
		return &ServerTransportResult{
			Options:   opts,
			Cleanup:   cleanup,
			Transport: TransportShmIPC,
			Endpoint:  sockPath,
		}, nil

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
	switch transport {
	case TransportShmIPC:
		sockPath := DefaultSocketPath(cfg.ServiceName, cfg.SocketDir)
		conf := shmipc.DefaultSessionManagerConfig()
		conf.Address = sockPath
		conf.Network = "unix"

		smgr, err := shmipc.NewSessionManager(conf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[Grove IPC] Warning: failed to initialize shmipc session manager (%v); falling back to UDS for %s\n", err, cfg.ServiceName)
			opts := []client.Option{
				client.WithHostPorts(sockPath),
			}
			return &ClientTransportResult{
				Options:   opts,
				Transport: TransportUDS,
				Endpoint:  sockPath,
			}, nil
		}

		dialer := &shmStreamDialer{smgr: smgr}
		opts := []client.Option{
			client.WithHostPorts(sockPath),
			client.WithDialer(dialer),
		}

		return &ClientTransportResult{
			Options:   opts,
			Transport: TransportShmIPC,
			Endpoint:  sockPath,
		}, nil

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
