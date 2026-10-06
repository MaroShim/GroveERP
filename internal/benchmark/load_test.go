package benchmark

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPercentile(t *testing.T) {
	s := make([]time.Duration, 100)
	for i := range s {
		s[i] = time.Duration(i+1) * time.Millisecond
	}
	cases := []struct {
		p    float64
		want time.Duration
	}{
		{0, 1 * time.Millisecond},
		{50, 50 * time.Millisecond},
		{95, 95 * time.Millisecond},
		{99, 99 * time.Millisecond},
		{100, 100 * time.Millisecond},
	}
	for _, c := range cases {
		if got := Percentile(s, c.p); got != c.want {
			t.Errorf("p%v = %v, want %v", c.p, got, c.want)
		}
	}
	if Percentile(nil, 50) != 0 {
		t.Error("empty slice must yield 0")
	}
}

func TestRunLoadBenchmark_Validation(t *testing.T) {
	ctx := context.Background()
	if _, err := RunLoadBenchmark(ctx, "http://x", 0, time.Second, 0); err == nil {
		t.Error("expected error for concurrency 0")
	}
	if _, err := RunLoadBenchmark(ctx, "http://x", MaxLoadConcurrency+1, time.Second, 0); err == nil {
		t.Error("expected error for excessive concurrency")
	}
	if _, err := RunLoadBenchmark(ctx, "http://x", 1, 0, 0); err == nil {
		t.Error("expected error for zero duration")
	}
}

func TestRunLoadBenchmark_Hermetic(t *testing.T) {
	var (
		seq     atomic.Int64
		mu      sync.Mutex
		settled = map[string]bool{}
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/dashboard/orders", func(w http.ResponseWriter, r *http.Request) {
		id := fmt.Sprintf("ord_TEST%d", seq.Add(1))
		mu.Lock()
		settled[id] = true
		mu.Unlock()
		fmt.Fprintf(w, "<table>ord_OLD1 ord_OLD2</table> Order %s dispatched successfully. Total: 1", id)
	})
	mux.HandleFunc("/dashboard/ledger", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var sb strings.Builder
		for id := range settled {
			sb.WriteString(id + " ")
		}
		fmt.Fprint(w, sb.String())
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res, err := RunLoadBenchmark(context.Background(), srv.URL, 4, 200*time.Millisecond, 2*time.Second)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Success == 0 {
		t.Fatal("expected successful orders")
	}
	if res.Failed != 0 {
		t.Errorf("expected 0 failures, got %d", res.Failed)
	}
	if res.TPS <= 0 {
		t.Errorf("expected positive TPS, got %v", res.TPS)
	}
	if !(res.Min <= res.P50 && res.P50 <= res.P95 && res.P95 <= res.P99 && res.P99 <= res.Max) {
		t.Errorf("percentiles not monotonic: %+v", res)
	}
	if res.DrainError != "" {
		t.Errorf("unexpected drain error: %s", res.DrainError)
	}

	report := FormatLoadReport(res)
	for _, want := range []string{"Measured TPS", "Latency p99", "Backlog Drain"} {
		if !strings.Contains(report, want) {
			t.Errorf("report missing %q:\n%s", want, report)
		}
	}
}

func TestRunLoadBenchmark_RejectedOrdersCountAsFailed(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/dashboard/orders", func(w http.ResponseWriter, r *http.Request) {
		// HTTP 200 with an error alert and a table that still lists old orders.
		fmt.Fprint(w, "<table>ord_OLD1 ord_OLD2</table> Stock reservation rejected for x: insufficient inventory stock")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res, err := RunLoadBenchmark(context.Background(), srv.URL, 2, 100*time.Millisecond, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Success != 0 {
		t.Errorf("rejected orders must not count as success, got %d", res.Success)
	}
	if res.Failed == 0 {
		t.Error("expected failures to be counted")
	}
}
