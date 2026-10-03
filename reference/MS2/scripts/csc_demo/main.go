package main

import (
	"context"
	"fmt"
	"log"
	"ms2/pkg/cache"
	"time"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Connect to Valkey (L2)
	c, err := cache.NewCache([]string{"localhost:6379"})
	if err != nil {
		log.Fatalf("Failed to connect to Valkey: %v", err)
	}
	defer c.Close()

	key := "test:csc:rueidis"
	value := "hello-rueidis"

	// 1. Initial Set
	fmt.Println("\n--- Step 1: Set Key ---")
	err = c.Set(ctx, key, value, time.Minute)
	if err != nil {
		log.Fatalf("Set failed: %v", err)
	}

	// 2. First Get (Will be L1 Miss / L2 Fetch)
	fmt.Println("\n--- Step 2: First Get (Expected L1 Miss) ---")
	val1, _ := c.Get(ctx, key, time.Minute)
	fmt.Printf("Val: %s\n", val1)

	// 3. Second Get (Expected L1 Hit)
	fmt.Println("\n--- Step 3: Second Get (Expected L1 Hit) ---")
	val2, _ := c.Get(ctx, key, time.Minute)
	fmt.Printf("Val: %s\n", val2)

	// 4. Reset Key
	fmt.Println("\n--- Step 4: Reset Key ---")
	err = c.Set(ctx, key, "updated-value", time.Minute)
	if err != nil {
		log.Fatalf("Set failed: %v", err)
	}

	// 5. Get After Reset
	fmt.Println("\n--- Step 5: Get After Reset (Expected L1 Miss due to invalidation) ---")
	val3, _ := c.Get(ctx, key, time.Minute)
	fmt.Printf("Val: %s\n", val3)

	fmt.Println("\nrueidis CSC test completed.")
}



