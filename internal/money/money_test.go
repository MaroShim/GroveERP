package money

import (
	"errors"
	"testing"
)

func TestApplyBasisPointsAndMultiplyRatio(t *testing.T) {
	// Korean VAT 10% (1000 bps) with truncation
	if got := ApplyBasisPoints(105, 1000, RoundTruncate); got != 10 {
		t.Fatalf("expected 10, got %d", got)
	}
	// Half-up: 105 * 10% = 10.5 -> 11
	if got := ApplyBasisPoints(105, 1000, RoundHalfUp); got != 11 {
		t.Fatalf("expected 11, got %d", got)
	}
	// Negative amount half-up away from zero: -105 * 10% = -10.5 -> -11
	if got := ApplyBasisPoints(-105, 1000, RoundHalfUp); got != -11 {
		t.Fatalf("expected -11, got %d", got)
	}

	// Overflow-safe large multiplication (1e15 * 1e6 / 1e6 == 1e15)
	got, err := MultiplyRatio(1_000_000_000_000_000, 1_000_000, 1_000_000, RoundTruncate)
	if err != nil || got != 1_000_000_000_000_000 {
		t.Fatalf("overflow-safe MultiplyRatio failed: got=%d err=%v", got, err)
	}

	if _, err := MultiplyRatio(100, 1, 0, RoundTruncate); !errors.Is(err, ErrInvalidDenominator) {
		t.Fatalf("expected ErrInvalidDenominator, got %v", err)
	}
}

func TestAllocateZeroLeakage(t *testing.T) {
	// Equal split of 100 across 3 items -> [34, 33, 33], sum == 100
	shares, err := Allocate(100, []int64{1, 1, 1})
	if err != nil {
		t.Fatalf("Allocate failed: %v", err)
	}
	var sum int64
	for _, s := range shares {
		sum += s
	}
	if sum != 100 || shares[0] != 34 || shares[1] != 33 || shares[2] != 33 {
		t.Fatalf("unexpected equal allocation: %v (sum=%d)", shares, sum)
	}

	// Negative total (Credit Note / Reversal allocation)
	negShares, err := Allocate(-100, []int64{1, 1, 1})
	if err != nil {
		t.Fatalf("negative Allocate failed: %v", err)
	}
	if negShares[0] != -34 || negShares[1] != -33 || negShares[2] != -33 {
		t.Fatalf("unexpected negative allocation: %v", negShares)
	}

	// Zero-weight entry never receives remainder
	zeroShares, err := Allocate(10, []int64{0, 1, 2})
	if err != nil {
		t.Fatalf("zero-weight Allocate failed: %v", err)
	}
	if zeroShares[0] != 0 || zeroShares[1]+zeroShares[2] != 10 {
		t.Fatalf("unexpected zero-weight allocation: %v", zeroShares)
	}

	for _, bad := range [][]int64{nil, {}, {0, 0}, {1, -1}} {
		if _, err := Allocate(100, bad); !errors.Is(err, ErrInvalidWeights) {
			t.Fatalf("expected ErrInvalidWeights for %v, got %v", bad, err)
		}
	}
}
