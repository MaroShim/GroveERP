package main

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

func main() {
	url := "http://localhost:3000/cached-data"
	rounds := 1000
	concurrency := 10

	fmt.Printf("Starting performance test: %d requests, %d concurrency\n", rounds, concurrency)

	start := time.Now()
	var wg sync.WaitGroup
	wg.Add(concurrency)

	results := make(chan time.Duration, rounds)

	for i := 0; i < concurrency; i++ {
		go func() {
			defer wg.Done()
			client := &http.Client{}
			for j := 0; j < rounds/concurrency; j++ {
				reqStart := time.Now()
				resp, err := client.Get(url)
				if err == nil {
					resp.Body.Close()
				}
				results <- time.Since(reqStart)
			}
		}()
	}

	wg.Wait()
	close(results)
	totalDuration := time.Since(start)

	var sum time.Duration
	var count int
	for d := range results {
		sum += d
		count++
	}

	avg := sum / time.Duration(count)
	rps := float64(count) / totalDuration.Seconds()

	fmt.Printf("\nTest Results:\n")
	fmt.Printf("Total Requests: %d\n", count)
	fmt.Printf("Total Time:     %v\n", totalDuration)
	fmt.Printf("Average Latency: %v\n", avg)
	fmt.Printf("Requests/sec:   %.2f\n", rps)
}


