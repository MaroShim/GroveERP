package doctor

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRunDiagnostics_Execution(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	report := RunDiagnostics(ctx)

	if len(report.Items) == 0 {
		t.Fatal("expected diagnostic items, got 0")
	}

	total := report.Passed + report.Warnings + report.Failures
	if total != len(report.Items) {
		t.Errorf("expected item counts to match: total=%d, items=%d", total, len(report.Items))
	}

	formatted := FormatReport(report)
	if !strings.Contains(formatted, "Grove Platform Self-Diagnostic Health Report") {
		t.Errorf("expected header in formatted report, got: %s", formatted)
	}
	if !strings.Contains(formatted, "Summary:") {
		t.Errorf("expected summary line in formatted report")
	}
}

func TestCheckGoVersion(t *testing.T) {
	item := checkGoVersion()
	if item.Category != "Toolchain" || item.Name != "Go Compiler" {
		t.Errorf("unexpected check item: %+v", item)
	}
	if item.Status != StatusOK {
		t.Logf("Go version check returned non-OK: %s (%s)", item.Status, item.Details)
	}
}
