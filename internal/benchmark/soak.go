package benchmark

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// SoakReport summarizes goroutine, heap, and error stability over a sustained load window.
type SoakReport struct {
	Duration          time.Duration
	Iterations        int64
	Errors            int64
	InitialGoroutines int
	PeakGoroutines    int
	FinalGoroutines   int
	FinalHeapMB       float64
}

// RunSoakCheck runs workFn across workers for duration, sampling goroutines and heap periodically.
func RunSoakCheck(
	ctx context.Context,
	duration time.Duration,
	sampleInterval time.Duration,
	workers int,
	maxGoroutineGrowth int,
	workFn func(context.Context) error,
) (*SoakReport, error) {
	if workers <= 0 {
		workers = 4
	}
	if sampleInterval <= 0 {
		sampleInterval = 200 * time.Millisecond
	}
	if duration <= 0 {
		duration = 1 * time.Second
	}

	runtime.GC()
	initialG := runtime.NumGoroutine()
	peakG := initialG

	runCtx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()

	var iters atomic.Int64
	var errs atomic.Int64
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for runCtx.Err() == nil {
				if err := workFn(runCtx); err != nil && runCtx.Err() == nil {
					errs.Add(1)
				}
				iters.Add(1)
			}
		}()
	}

	ticker := time.NewTicker(sampleInterval)
	defer ticker.Stop()
	for runCtx.Err() == nil {
		select {
		case <-runCtx.Done():
		case <-ticker.C:
			if g := runtime.NumGoroutine(); g > peakG {
				peakG = g
			}
		}
	}
	wg.Wait()

	runtime.GC()
	finalG := runtime.NumGoroutine()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	rep := &SoakReport{
		Duration:          duration,
		Iterations:        iters.Load(),
		Errors:            errs.Load(),
		InitialGoroutines: initialG,
		PeakGoroutines:    peakG,
		FinalGoroutines:   finalG,
		FinalHeapMB:       float64(ms.HeapAlloc) / (1024 * 1024),
	}
	if rep.Errors > 0 {
		return rep, fmt.Errorf("soak check recorded %d errors", rep.Errors)
	}
	if maxGoroutineGrowth > 0 && finalG-initialG > maxGoroutineGrowth {
		return rep, fmt.Errorf("potential goroutine leak: initial=%d final=%d (growth=%d > max=%d)",
			initialG, finalG, finalG-initialG, maxGoroutineGrowth)
	}
	return rep, nil
}
