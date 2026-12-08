package money

import (
	"errors"
	"math/big"
)

var (
	ErrInvalidDenominator = errors.New("money: denominator must be positive")
	ErrInvalidWeights     = errors.New("money: weights must be non-empty, non-negative, and sum > 0")
)

// RoundingMode controls how fractional remainders are handled on integer minor units.
type RoundingMode int

const (
	// RoundTruncate truncates toward zero (standard for Korean VAT under 1 KRW).
	RoundTruncate RoundingMode = iota
	// RoundHalfUp rounds halves away from zero (commercial standard).
	RoundHalfUp
)

// ApplyBasisPoints applies a rate in basis points (10000 bps = 100%, 1000 bps = 10%).
func ApplyBasisPoints(amount, bps int64, mode RoundingMode) int64 {
	res, _ := MultiplyRatio(amount, bps, 10000, mode)
	return res
}

// MultiplyRatio computes (amount * num) / den using arbitrary-precision intermediates
// to prevent int64 multiplication overflow, applying mode to the remainder.
func MultiplyRatio(amount, num, den int64, mode RoundingMode) (int64, error) {
	if den <= 0 {
		return 0, ErrInvalidDenominator
	}
	if amount == 0 || num == 0 {
		return 0, nil
	}

	prod := new(big.Int).Mul(big.NewInt(amount), big.NewInt(num))
	denBig := big.NewInt(den)
	quot, rem := new(big.Int).QuoRem(prod, denBig, new(big.Int))

	if mode == RoundHalfUp && rem.Sign() != 0 {
		absRem2 := new(big.Int).Abs(rem)
		absRem2.Lsh(absRem2, 1)
		if absRem2.Cmp(denBig) >= 0 {
			if prod.Sign() >= 0 {
				quot.Add(quot, big.NewInt(1))
			} else {
				quot.Sub(quot, big.NewInt(1))
			}
		}
	}
	return quot.Int64(), nil
}

// Allocate splits total proportionally across weights so that sum(result) == total
// with zero rounding leakage (remainder units distributed deterministically from index 0).
func Allocate(total int64, weights []int64) ([]int64, error) {
	if len(weights) == 0 {
		return nil, ErrInvalidWeights
	}
	var sumWeights int64
	for _, w := range weights {
		if w < 0 {
			return nil, ErrInvalidWeights
		}
		sumWeights += w
	}
	if sumWeights <= 0 {
		return nil, ErrInvalidWeights
	}

	out := make([]int64, len(weights))
	var allocated int64
	for i, w := range weights {
		share, err := MultiplyRatio(total, w, sumWeights, RoundTruncate)
		if err != nil {
			return nil, err
		}
		out[i] = share
		allocated += share
	}

	remainder := total - allocated
	step := int64(1)
	if remainder < 0 {
		step = -1
		remainder = -remainder
	}
	for i := 0; remainder > 0; i = (i + 1) % len(out) {
		if weights[i] == 0 {
			continue
		}
		out[i] += step
		remainder--
	}
	return out, nil
}
