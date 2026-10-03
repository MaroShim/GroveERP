package benchmark

import (
	"strings"
	"testing"
	"time"
)

func TestFormatDuration(t *testing.T) {
	d1 := 500 * time.Microsecond
	s1 := formatDuration(d1)
	if !strings.Contains(s1, "µs") {
		t.Errorf("expected µs, got %s", s1)
	}

	d2 := 12500 * time.Microsecond
	s2 := formatDuration(d2)
	if !strings.Contains(s2, "ms") {
		t.Errorf("expected ms, got %s", s2)
	}
}

func TestFormatBenchmarkReport(t *testing.T) {
	res := &BenchmarkResult{
		TargetURL:        "http://localhost:8080",
		LivezLatency:     1500 * time.Microsecond,
		CatalogLatency:   4200 * time.Microsecond,
		OrderHTTPLatency: 28 * time.Millisecond,
		OrderID:          "ord_test_123",
		InvoiceID:        "inv_test_456",
		OutboxNatsDelta:  140 * time.Millisecond,
		TotalE2ESettled:  168 * time.Millisecond,
		Passed:           true,
	}

	report := FormatBenchmarkReport(res)
	if !strings.Contains(report, "ord_test_123") {
		t.Errorf("expected report to contain order ID, got %s", report)
	}
	if !strings.Contains(report, "Estimated Transaction Capacity (TPS)") {
		t.Errorf("expected report to contain TPS section, got %s", report)
	}
	if !strings.Contains(report, "[EXCELLENT]") {
		t.Errorf("expected report to contain EXCELLENT rating, got %s", report)
	}
}
