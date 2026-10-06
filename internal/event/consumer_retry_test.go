package event

import (
	"testing"
	"time"
)

func TestRetryDelay_ExponentialAndCapped(t *testing.T) {
	cases := []struct {
		attempt uint64
		want    time.Duration
	}{
		{0, 200 * time.Millisecond},
		{1, 200 * time.Millisecond},
		{2, 400 * time.Millisecond},
		{3, 800 * time.Millisecond},
		{4, 1600 * time.Millisecond},
		{5, 3200 * time.Millisecond},
		{6, 5 * time.Second},
		{100, 5 * time.Second},
	}
	for _, c := range cases {
		if got := retryDelay(c.attempt); got != c.want {
			t.Errorf("retryDelay(%d) = %v, want %v", c.attempt, got, c.want)
		}
	}
}

func TestMaxDeliverAttempts_Bounded(t *testing.T) {
	if MaxDeliverAttempts < 1 {
		t.Fatalf("MaxDeliverAttempts must be positive, got %d", MaxDeliverAttempts)
	}
}
