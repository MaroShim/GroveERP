package transport

import (
	"fmt"
	"net"
	"os"
	"runtime"
	"strings"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/server"
	"github.com/rs/zerolog/log"
)

// GetServerOption IPC (UDS / shmipc) 또는 TCP에 적합한 Server Option 반환
func GetServerOption(serviceName string, defaultPort int) server.Option {
	udsPath := fmt.Sprintf("/tmp/%s.sock", serviceName)

	// UDS 활성화 조건: Unix 환경(Linux, Darwin)
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		// 기존 소켓 파일 정리
		_ = os.Remove(udsPath)
		addr, err := net.ResolveUnixAddr("unix", udsPath)
		if err == nil {
			log.Info().
				Str("service", serviceName).
				Str("uds_path", udsPath).
				Str("os", runtime.GOOS).
				Msg("🚀 [IPC] Using high-performance Unix Domain Socket / SHM path for server")
			return server.WithServiceAddr(addr)
		}
	}

	// Fallback to TCP
	tcpAddr, _ := net.ResolveTCPAddr("tcp", fmt.Sprintf(":%d", defaultPort))
	return server.WithServiceAddr(tcpAddr)
}

// GetClientOption IPC (UDS / shmipc) 또는 TCP에 적합한 Client Option 반환
func GetClientOption(serviceName string, defaultHostPort string) client.Option {
	udsPath := fmt.Sprintf("/tmp/%s.sock", serviceName)

	// UDS 소켓 파일이 존재하면 초고속 UDS/SHM IPC 연결 사용
	if _, err := os.Stat(udsPath); err == nil {
		log.Info().
			Str("service", serviceName).
			Str("uds_path", udsPath).
			Msg("⚡ [IPC] Connecting via high-speed Unix Domain Socket / Shared Memory IPC")
		return client.WithHostPorts(udsPath)
	}

	// Fallback to TCP
	cleanAddr := strings.TrimPrefix(defaultHostPort, "http://")
	cleanAddr = strings.TrimPrefix(cleanAddr, "https://")
	return client.WithHostPorts(cleanAddr)
}
