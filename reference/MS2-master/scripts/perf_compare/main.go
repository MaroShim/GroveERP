package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type Response struct {
	ProcessTime int64 `json:"process_time"`
}

func runTest(label, url string, rounds, concurrency int) {
	fmt.Printf("\nRunning test [%s]: %d requests, %d concurrency\n", label, rounds, concurrency)

	client := &http.Client{
		Transport: &http.Transport{
			MaxIdleConns:        1000,
			MaxIdleConnsPerHost: 1000,
			IdleConnTimeout:     90 * time.Second,
		},
	}

	start := time.Now()
	var wg sync.WaitGroup
	wg.Add(concurrency)

	var mu sync.Mutex
	var totalInternalTime int64

	for i := 0; i < concurrency; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < rounds/concurrency; j++ {
				resp, err := client.Get(url)
				if err == nil {
					var r Response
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

	fmt.Printf("Results for [%s]:\n", label)
	fmt.Printf("  Average RTT:      %v\n", avgRTT)
	fmt.Printf("  Avg Internal:     %v\n", avgInternal)
	fmt.Printf("  Requests/sec:     %.2f\n", rps)
}

func main() {
	rounds := 5000
	concurrency := 50
	baseUrl := "http://127.0.0.1:3000"

	// 1. Initial hit to warm up
	http.Get(baseUrl + "/cached-data")
	http.Get(baseUrl + "/standard-data")

	runTest("Standard Redis (L2)", baseUrl+"/standard-data", rounds, concurrency)
	runTest("rueidis CSC (L1)", baseUrl+"/cached-data", rounds, concurrency)
}


