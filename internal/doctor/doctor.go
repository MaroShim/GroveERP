package doctor

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// CheckStatus represents the health evaluation of an individual diagnostic probe.
type CheckStatus string

const (
	StatusOK   CheckStatus = "OK"
	StatusWarn CheckStatus = "WARN"
	StatusFail CheckStatus = "FAIL"
)

// DiagnosticItem records a single health verification result.
type DiagnosticItem struct {
	Category    string
	Name        string
	Status      CheckStatus
	Details     string
	Remediation string
}

// DiagnosticReport aggregates all probe results and summarizes system readiness.
type DiagnosticReport struct {
	Items    []DiagnosticItem
	Passed   int
	Warnings int
	Failures int
}

// PortProbe defines a network port and its associated service.
type PortProbe struct {
	Port        int
	ServiceName string
	Description string
}

var DefaultPortProbes = []PortProbe{
	{Port: 8080, ServiceName: "Hertz Gateway / Web UI", Description: "REST API, Swagger, htmx Dashboard"},
	{Port: 5432, ServiceName: "PostgreSQL 16", Description: "Primary ERP RDBMS SSOT"},
	{Port: 3306, ServiceName: "MariaDB 11", Description: "Secondary Dual-Engine RDBMS"},
	{Port: 6379, ServiceName: "Valkey 7", Description: "L1/L2 Cache & Distributed Lock"},
	{Port: 4222, ServiceName: "NATS JetStream", Description: "Event Streaming & Outbox Dispatch"},
	{Port: 8500, ServiceName: "Consul Agent", Description: "Service Discovery & Registry"},
	{Port: 8090, ServiceName: "PocketBase", Description: "Authentication IdP Provider"},
	{Port: 16686, ServiceName: "Jaeger UI", Description: "Distributed APM Tracing UI"},
	{Port: 4317, ServiceName: "OTLP gRPC Exporter", Description: "OpenTelemetry Collector Ingestion"},
}

// RunDiagnostics conducts end-to-end self-diagnostic probes across tools, runtime, and ports.
func RunDiagnostics(ctx context.Context) DiagnosticReport {
	report := DiagnosticReport{}

	// 1. Toolchain & Runtime Probes
	report.add(checkGoVersion())
	report.add(checkExecutable("Docker Daemon", "docker", []string{"info"}, "Ensure Docker Desktop or OrbStack is running."))
	report.add(checkExecutable("Protobuf Compiler", "protoc", []string{"--version"}, "Install via 'brew install protobuf'."))
	report.add(checkExecutable("Kitex RPC Generator", "kitex", []string{"-version"}, "Install via 'go install github.com/cloudwego/kitex/tool/cmd/kitex@latest'."))
	report.add(checkExecutable("Buf CLI", "buf", []string{"--version"}, "Install via 'brew install bufbuild/buf/buf'."))

	// 2. Network Port Probes
	for _, p := range DefaultPortProbes {
		report.add(checkPort(p))
	}

	return report
}

func (r *DiagnosticReport) add(item DiagnosticItem) {
	r.Items = append(r.Items, item)
	switch item.Status {
	case StatusOK:
		r.Passed++
	case StatusWarn:
		r.Warnings++
	case StatusFail:
		r.Failures++
	}
}

func checkGoVersion() DiagnosticItem {
	ver := runtime.Version()
	// Minimum supported version is Go 1.22
	if strings.HasPrefix(ver, "go1.2") || strings.HasPrefix(ver, "go1.3") {
		return DiagnosticItem{
			Category: "Toolchain",
			Name:     "Go Compiler",
			Status:   StatusOK,
			Details:  fmt.Sprintf("%s (%s/%s)", ver, runtime.GOOS, runtime.GOARCH),
		}
	}
	return DiagnosticItem{
		Category:    "Toolchain",
		Name:        "Go Compiler",
		Status:      StatusWarn,
		Details:     fmt.Sprintf("Current version: %s. Grove recommends Go >= 1.22", ver),
		Remediation: "Upgrade Go compiler to version 1.22 or higher.",
	}
}

func checkExecutable(name, bin string, args []string, fix string) DiagnosticItem {
	path, err := exec.LookPath(bin)
	if err != nil {
		return DiagnosticItem{
			Category:    "Toolchain",
			Name:        name,
			Status:      StatusWarn,
			Details:     fmt.Sprintf("Binary %q not found in PATH", bin),
			Remediation: fix,
		}
	}

	cmd := exec.Command(path, args...)
	out, err := cmd.Output()
	if err != nil {
		return DiagnosticItem{
			Category:    "Toolchain",
			Name:        name,
			Status:      StatusWarn,
			Details:     fmt.Sprintf("Installed at %s, but execution returned error: %v", path, err),
			Remediation: fix,
		}
	}

	firstLine := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	if len(firstLine) > 50 {
		firstLine = firstLine[:47] + "..."
	}
	if firstLine == "" {
		firstLine = "Available"
	}

	return DiagnosticItem{
		Category: "Toolchain",
		Name:     name,
		Status:   StatusOK,
		Details:  fmt.Sprintf("%s (%s)", path, firstLine),
	}
}

func checkPort(p PortProbe) DiagnosticItem {
	address := fmt.Sprintf("127.0.0.1:%d", p.Port)
	conn, err := net.DialTimeout("tcp", address, 300*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return DiagnosticItem{
			Category: "Network Port",
			Name:     fmt.Sprintf(":%d (%s)", p.Port, p.ServiceName),
			Status:   StatusOK,
			Details:  fmt.Sprintf("LISTENING (%s)", p.Description),
		}
	}

	remediation := "Run 'grove dev up' to start the local infrastructure container."
	if p.Port == 8080 {
		remediation = "Run 'grove run --mode=monolith' to start the gateway server."
	}

	return DiagnosticItem{
		Category:    "Network Port",
		Name:        fmt.Sprintf(":%d (%s)", p.Port, p.ServiceName),
		Status:      StatusWarn,
		Details:     fmt.Sprintf("INACTIVE / CLOSED (%s)", p.Description),
		Remediation: remediation,
	}
}

// FormatReport outputs an ANSI-colored diagnostic dashboard suitable for terminal display.
func FormatReport(r DiagnosticReport) string {
	var sb strings.Builder

	sb.WriteString("\n=== Grove Platform Self-Diagnostic Health Report (Rule 28) ===\n\n")

	currCat := ""
	for _, it := range r.Items {
		if it.Category != currCat {
			currCat = it.Category
			sb.WriteString(fmt.Sprintf("[%s]\n", currCat))
		}

		statusBadge := ""
		switch it.Status {
		case StatusOK:
			statusBadge = "\033[32m[OK]\033[0m  "
		case StatusWarn:
			statusBadge = "\033[33m[WARN]\033[0m"
		case StatusFail:
			statusBadge = "\033[31m[FAIL]\033[0m"
		}

		sb.WriteString(fmt.Sprintf("  %s %-32s : %s\n", statusBadge, it.Name, it.Details))
		if it.Remediation != "" && it.Status != StatusOK {
			sb.WriteString(fmt.Sprintf("         \033[90m-> Fix: %s\033[0m\n", it.Remediation))
		}
	}

	sb.WriteString("\n--------------------------------------------------------------\n")
	sb.WriteString(fmt.Sprintf("Summary: %d Passed, %d Warnings, %d Failures\n", r.Passed, r.Warnings, r.Failures))

	if r.Failures > 0 {
		sb.WriteString("\033[31mResult: Critical issues detected. Please resolve failures before running in production.\033[0m\n\n")
	} else if r.Warnings > 0 {
		sb.WriteString("\033[33mResult: System operational with warnings. Local dev containers may need 'grove dev up'.\033[0m\n\n")
	} else {
		sb.WriteString("\033[32mResult: All systems green. Platform ready for Monolith & Microservice execution.\033[0m\n\n")
	}

	return sb.String()
}
