package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type ProfileResponse struct {
	ProcessTime int64                  `json:"process_time"`
	Profile     map[string]interface{} `json:"profile"`
}

func main() {
	rounds := 1000
	concurrency := 20
	baseUrl := "http://127.0.0.1:3000/profile/test-user"

	fmt.Printf("Starting Database Integration Test: %d requests, %d concurrency\n", rounds, concurrency)

	client := &http.Client{
		Transport: &http.Transport{
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 100,
		},
	}

	// Warm up
	http.Get(baseUrl)

	start := time.Now()
	var wg sync.WaitGroup
	wg.Add(concurrency)

	var mu sync.Mutex
	var totalInternalTime int64

	for i := 0; i < concurrency; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < rounds/concurrency; j++ {
				resp, err := client.Get(baseUrl)
				if err == nil {
					var r ProfileResponse
					json.NewDecoder(resp.Body).Decode(&r)
					resp.Body.Close()

					mu.Lock()
					totalInternalTime += r.ProcessTime
					mu.Unlock()
				}
			}
		}()
	}

	wg.Wait()
	totalDuration := time.Since(start)
	rps := float64(rounds) / totalDuration.Seconds()
	avgRTT := totalDuration / time.Duration(rounds)
	avgInternal := time.Duration(totalInternalTime / int64(rounds))

	fmt.Printf("\nDatabase Access Results (via PgBouncer):\n")
	fmt.Printf("  Average RTT:      %v\n", avgRTT)
	fmt.Printf("  Avg Internal:     %v\n", avgInternal)
	fmt.Printf("  Requests/sec:     %.2f\n", rps)
}


