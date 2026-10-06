package benchmark

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// MaxLoadConcurrency bounds worker goroutines to protect the client host.
	MaxLoadConcurrency = 1024
	// maxLatencySamples caps in-memory latency samples (bounded buffers).
	maxLatencySamples = 1_000_000
)

// orderDispatchedRegex matches the success alert only. The response also embeds
// the recent-orders table, so a bare ord_ match could pick up an unrelated order.
var orderDispatchedRegex = regexp.MustCompile(`Order (ord_[0-9A-Za-z]+) dispatched successfully`)

// LoadResult holds measured (not estimated) throughput and latency statistics.
type LoadResult struct {
	TargetURL   string
	Concurrency int
	Duration    time.Duration // actual wall-clock of the load phase
	Success     int64
	Failed      int64
	TPS         float64
	Min         time.Duration
	Mean        time.Duration
	P50         time.Duration
	P95         time.Duration
	P99         time.Duration
	Max         time.Duration
	// DrainTime is the time from load end until the last accepted order
	// appeared in the ledger (async settlement backlog drain). Zero if unknown.
	DrainTime  time.Duration
	DrainError string
}

// Percentile returns the p-th percentile (0..100) of an ascending-sorted slice
// using the nearest-rank method.
func Percentile(sorted []time.Duration, p float64) time.Duration {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if p <= 0 {
		return sorted[0]
	}
	rank := int(p/100.0*float64(n) + 0.999999999)
	if rank < 1 {
		rank = 1
	}
	if rank > n {
		rank = n
	}
	return sorted[rank-1]
}

// summarize fills latency statistics from raw samples.
func summarize(r *LoadResult, samples []time.Duration) {
	if len(samples) == 0 {
		return
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	var sum time.Duration
	for _, s := range samples {
		sum += s
	}
	r.Min = samples[0]
	r.Max = samples[len(samples)-1]
	r.Mean = sum / time.Duration(len(samples))
	r.P50 = Percentile(samples, 50)
	r.P95 = Percentile(samples, 95)
	r.P99 = Percentile(samples, 99)
}

// RunLoadBenchmark submits orders from `concurrency` workers for `duration`
// and reports measured TPS and latency percentiles. After the load stops it
// waits (bounded by drainTimeout) for the last accepted order to settle.
func RunLoadBenchmark(ctx context.Context, targetURL string, concurrency int, duration, drainTimeout time.Duration) (*LoadResult, error) {
	if targetURL == "" {
		targetURL = "http://localhost:8080"
	}
	targetURL = strings.TrimRight(targetURL, "/")
	if concurrency < 1 || concurrency > MaxLoadConcurrency {
		return nil, fmt.Errorf("concurrency must be between 1 and %d, got %d", MaxLoadConcurrency, concurrency)
	}
	if duration <= 0 {
		return nil, fmt.Errorf("duration must be positive, got %s", duration)
	}

	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        concurrency,
			MaxIdleConnsPerHost: concurrency,
		},
	}

	loadCtx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		samples = make([]time.Duration, 0, 4096)
		success atomic.Int64
		failed  atomic.Int64
		lastID  atomic.Value // string
		runID   = time.Now().UnixNano()
	)

	start := time.Now()
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			local := make([]time.Duration, 0, 1024)
			for seq := 0; loadCtx.Err() == nil; seq++ {
				form := url.Values{}
				form.Set("customer_id", fmt.Sprintf("cust_load_%d_%d_%d", runID, worker, seq))
				form.Set("sku", "HERMAN-AERON-B")
				form.Set("quantity", "1")
				form.Set("price", "2190000")

				req, err := http.NewRequestWithContext(loadCtx, http.MethodPost, targetURL+"/dashboard/orders", strings.NewReader(form.Encode()))
				if err != nil {
					failed.Add(1)
					continue
				}
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

				t := time.Now()
				resp, err := client.Do(req)
				if err != nil {
					if loadCtx.Err() == nil {
						failed.Add(1)
					}
					continue
				}
				body, rerr := io.ReadAll(resp.Body)
				resp.Body.Close()
				lat := time.Since(t)

				var id string
				if m := orderDispatchedRegex.FindStringSubmatch(string(body)); len(m) == 2 {
					id = m[1]
				}
				if rerr != nil || resp.StatusCode >= 400 || id == "" {
					failed.Add(1)
					continue
				}
				success.Add(1)
				lastID.Store(id)
				if len(local) < maxLatencySamples/concurrency {
					local = append(local, lat)
				}
			}
			mu.Lock()
			samples = append(samples, local...)
			mu.Unlock()
		}(w)
	}
	wg.Wait()
	elapsed := time.Since(start)

	res := &LoadResult{
		TargetURL:   targetURL,
		Concurrency: concurrency,
		Duration:    elapsed,
		Success:     success.Load(),
		Failed:      failed.Load(),
	}
	if elapsed > 0 {
		res.TPS = float64(res.Success) / elapsed.Seconds()
	}
	summarize(res, samples)

	if id, ok := lastID.Load().(string); ok && drainTimeout > 0 {
		res.DrainTime, res.DrainError = waitForSettlement(ctx, client, targetURL, id, drainTimeout)
	}
	return res, nil
}

// waitForSettlement polls the ledger until orderID shows up or timeout elapses.
func waitForSettlement(ctx context.Context, client *http.Client, targetURL, orderID string, timeout time.Duration) (time.Duration, string) {
	start := time.Now()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()

	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL+"/dashboard/ledger", nil)
		if err != nil {
			return 0, err.Error()
		}
		if resp, err := client.Do(req); err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if strings.Contains(string(b), orderID) {
				return time.Since(start), ""
			}
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err().Error()
		case <-deadline.C:
			return 0, fmt.Sprintf("settlement of %s not observed within %s", orderID, timeout)
		case <-tick.C:
		}
	}
}

// FormatLoadReport renders the load benchmark scorecard.
func FormatLoadReport(r *LoadResult) string {
	var sb strings.Builder
	line := "--------------------------------------------------------------------\n"
	sb.WriteString("\n=== Grove Load Benchmark Report (measured) ===\n\n")
	sb.WriteString(fmt.Sprintf("Target Endpoint : %s\n", r.TargetURL))
	sb.WriteString(fmt.Sprintf("Concurrency     : %d workers\n", r.Concurrency))
	sb.WriteString(fmt.Sprintf("Load Duration   : %.2f s\n", r.Duration.Seconds()))
	sb.WriteString(line)
	sb.WriteString(fmt.Sprintf("Orders Accepted : %d\n", r.Success))
	sb.WriteString(fmt.Sprintf("Orders Failed   : %d\n", r.Failed))
	sb.WriteString(fmt.Sprintf("Measured TPS    : %.1f orders/sec\n", r.TPS))
	sb.WriteString(line)
	sb.WriteString(fmt.Sprintf("%-16s: %10s\n", "Latency min", formatDuration(r.Min)))
	sb.WriteString(fmt.Sprintf("%-16s: %10s\n", "Latency mean", formatDuration(r.Mean)))
	sb.WriteString(fmt.Sprintf("%-16s: %10s\n", "Latency p50", formatDuration(r.P50)))
	sb.WriteString(fmt.Sprintf("%-16s: %10s\n", "Latency p95", formatDuration(r.P95)))
	sb.WriteString(fmt.Sprintf("%-16s: %10s\n", "Latency p99", formatDuration(r.P99)))
	sb.WriteString(fmt.Sprintf("%-16s: %10s\n", "Latency max", formatDuration(r.Max)))
	sb.WriteString(line)
	if r.DrainError != "" {
		sb.WriteString(fmt.Sprintf("Backlog Drain   : not settled (%s)\n", r.DrainError))
	} else {
		sb.WriteString(fmt.Sprintf("Backlog Drain   : last order settled %s after load end\n", formatDuration(r.DrainTime)))
	}
	sb.WriteString(line + "\n")
	return sb.String()
}
