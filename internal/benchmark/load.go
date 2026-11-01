package benchmark

import (
	"context"
	"encoding/json"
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
var (
	orderDispatchedRegex = regexp.MustCompile(`Order (ord_[0-9A-Za-z]+) dispatched successfully`)
	apiOrderIDRegex      = regexp.MustCompile(`"id"\s*:\s*"(ord_[0-9A-Za-z]+)"`)
)

// LoadConfig configures parameters for the measured load benchmark.
type LoadConfig struct {
	TargetURL    string
	Concurrency  int
	Duration     time.Duration
	DrainTimeout time.Duration
	Endpoint     string // "dashboard" (HTML Form) or "api" (JSON REST)
	SKUCount     int    // number of SKUs to distribute across in API mode (default: 100)
	CustomerID   string // customer ID for orders in API mode (default: "cust_bench")
	AuthToken    string // optional Bearer token; acquired automatically if empty in API mode
}

// LoadResult holds measured (not estimated) throughput and latency statistics.
type LoadResult struct {
	TargetURL   string
	Endpoint    string
	SKUCount    int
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
	DrainTime   time.Duration
	DrainError  string
	LastError   string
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
// and reports measured TPS and latency percentiles. It defaults to the HTML form endpoint
// for backwards compatibility.
func RunLoadBenchmark(ctx context.Context, targetURL string, concurrency int, duration, drainTimeout time.Duration) (*LoadResult, error) {
	return RunLoadBenchmarkWithConfig(ctx, LoadConfig{
		TargetURL:    targetURL,
		Concurrency:  concurrency,
		Duration:     duration,
		DrainTimeout: drainTimeout,
		Endpoint:     "dashboard",
	})
}

// obtainBenchmarkToken requests a valid JWT admin token from /api/auth/token.
func obtainBenchmarkToken(ctx context.Context, client *http.Client, targetURL string) (string, error) {
	reqBody := strings.NewReader(`{"user_id":"admin","role":"admin"}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL+"/api/auth/token", reqBody)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("auth token request returned HTTP %d: %s", resp.StatusCode, string(body))
	}

	var res struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return "", fmt.Errorf("malformed auth token response: %w", err)
	}
	if res.Token == "" {
		return "", fmt.Errorf("received empty token in response")
	}
	return res.Token, nil
}

// RunLoadBenchmarkWithConfig executes measured load testing using the specified LoadConfig.
// Supports both dashboard HTML form and high-throughput JSON REST API with multi-SKU distribution.
func RunLoadBenchmarkWithConfig(ctx context.Context, cfg LoadConfig) (*LoadResult, error) {
	if cfg.TargetURL == "" {
		cfg.TargetURL = "http://localhost:8080"
	}
	cfg.TargetURL = strings.TrimRight(cfg.TargetURL, "/")
	if cfg.Concurrency < 1 || cfg.Concurrency > MaxLoadConcurrency {
		return nil, fmt.Errorf("concurrency must be between 1 and %d, got %d", MaxLoadConcurrency, cfg.Concurrency)
	}
	if cfg.Duration <= 0 {
		return nil, fmt.Errorf("duration must be positive, got %s", cfg.Duration)
	}

	if cfg.Endpoint == "" {
		cfg.Endpoint = "dashboard"
	}
	cfg.Endpoint = strings.ToLower(cfg.Endpoint)
	isAPI := cfg.Endpoint == "api"

	if isAPI {
		if cfg.SKUCount <= 0 {
			cfg.SKUCount = 100
		}
		if cfg.CustomerID == "" {
			cfg.CustomerID = "cust_bench"
		}
	}

	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        cfg.Concurrency * 4,
			MaxIdleConnsPerHost: cfg.Concurrency * 4,
			IdleConnTimeout:     90 * time.Second,
			DisableKeepAlives:   false,
		},
	}

	// In API mode, acquire Bearer token if not explicitly provided
	if isAPI && cfg.AuthToken == "" {
		tok, err := obtainBenchmarkToken(ctx, client, cfg.TargetURL)
		if err != nil {
			return nil, fmt.Errorf("failed to obtain auth token for API benchmark: %w", err)
		}
		cfg.AuthToken = tok
	}

	loadCtx, cancel := context.WithTimeout(ctx, cfg.Duration)
	defer cancel()

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		samples = make([]time.Duration, 0, 4096)
		success atomic.Int64
		failed  atomic.Int64
		lastID  atomic.Value // string
		lastErr atomic.Value // string
		runID   = time.Now().UnixNano()
	)

	start := time.Now()
	for w := 0; w < cfg.Concurrency; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			local := make([]time.Duration, 0, 1024)
			for seq := 0; loadCtx.Err() == nil; seq++ {
				var (
					req *http.Request
					err error
				)

				if isAPI {
					skuIdx := (worker*1000000 + seq) % cfg.SKUCount
					itemID := fmt.Sprintf("bench_prod_%03d", skuIdx)
					payload := fmt.Sprintf(`{"customer_id":"%s","items":[{"item_id":"%s","quantity":1}]}`, cfg.CustomerID, itemID)
					req, err = http.NewRequestWithContext(loadCtx, http.MethodPost, cfg.TargetURL+"/api/orders", strings.NewReader(payload))
					if err != nil {
						failed.Add(1)
						continue
					}
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("Idempotency-Key", fmt.Sprintf("ik_bench_%d_%d_%d", runID, worker, seq))
					if cfg.AuthToken != "" {
						req.Header.Set("Authorization", "Bearer "+cfg.AuthToken)
					}
				} else {
					form := url.Values{}
					form.Set("customer_id", fmt.Sprintf("cust_load_%d_%d_%d", runID, worker, seq))
					form.Set("sku", "HERMAN-AERON-B")
					form.Set("quantity", "1")
					form.Set("price", "2190000")

					req, err = http.NewRequestWithContext(loadCtx, http.MethodPost, cfg.TargetURL+"/dashboard/orders", strings.NewReader(form.Encode()))
					if err != nil {
						failed.Add(1)
						continue
					}
					req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				}

				t := time.Now()
				resp, err := client.Do(req)
				if err != nil {
					if loadCtx.Err() == nil {
						failed.Add(1)
						lastErr.Store(err.Error())
					}
					continue
				}
				body, rerr := io.ReadAll(resp.Body)
				resp.Body.Close()
				lat := time.Since(t)

				var id string
				if isAPI {
					if m := apiOrderIDRegex.FindStringSubmatch(string(body)); len(m) == 2 {
						id = m[1]
					}
				} else {
					if m := orderDispatchedRegex.FindStringSubmatch(string(body)); len(m) == 2 {
						id = m[1]
					}
				}

				if rerr != nil || resp.StatusCode >= 400 || id == "" {
					failed.Add(1)
					if resp.StatusCode >= 400 {
						lastErr.Store(fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))))
					}
					continue
				}
				success.Add(1)
				lastID.Store(id)
				if len(local) < maxLatencySamples/cfg.Concurrency {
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

	var lastErrStr string
	if v, ok := lastErr.Load().(string); ok {
		lastErrStr = v
	}

	res := &LoadResult{
		TargetURL:   cfg.TargetURL,
		Endpoint:    cfg.Endpoint,
		SKUCount:    cfg.SKUCount,
		Concurrency: cfg.Concurrency,
		Duration:    elapsed,
		Success:     success.Load(),
		Failed:      failed.Load(),
		LastError:   lastErrStr,
	}
	if elapsed > 0 {
		res.TPS = float64(res.Success) / elapsed.Seconds()
	}
	summarize(res, samples)

	if id, ok := lastID.Load().(string); ok && cfg.DrainTimeout > 0 {
		res.DrainTime, res.DrainError = waitForSettlement(ctx, client, cfg.TargetURL, id, cfg.DrainTimeout)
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
	if r.Endpoint == "api" {
		sb.WriteString(fmt.Sprintf("Target Endpoint : %s/api/orders [JSON REST]\n", r.TargetURL))
		sb.WriteString(fmt.Sprintf("SKU Distribution: %d products (multi-SKU concurrency)\n", r.SKUCount))
	} else {
		sb.WriteString(fmt.Sprintf("Target Endpoint : %s/dashboard/orders [HTML Form]\n", r.TargetURL))
	}
	sb.WriteString(fmt.Sprintf("Concurrency     : %d workers\n", r.Concurrency))
	sb.WriteString(fmt.Sprintf("Load Duration   : %.2f s\n", r.Duration.Seconds()))
	sb.WriteString(line)
	sb.WriteString(fmt.Sprintf("Orders Accepted : %d\n", r.Success))
	sb.WriteString(fmt.Sprintf("Orders Failed   : %d\n", r.Failed))
	if r.LastError != "" && r.Failed > 0 {
		sb.WriteString(fmt.Sprintf("Last Failure    : %s\n", r.LastError))
	}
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
