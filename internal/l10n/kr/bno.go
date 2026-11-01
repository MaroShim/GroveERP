package kr

import "strings"

// BNOValidator implements l10n.BusinessNumberValidator for the Republic of Korea.
// Validates 10-digit Korean Business Registration Numbers (사업자등록번호)
// based on the National Tax Service (국세청) Modulus-10 checksum algorithm.
type BNOValidator struct{}

// NewBNOValidator returns a new instance of Korean BNO validator.
func NewBNOValidator() *BNOValidator {
	return &BNOValidator{}
}

// Weights defined by Korean National Tax Service for digits 1 through 9.
var bnoWeights = [9]int{1, 3, 7, 1, 3, 7, 1, 3, 5}

// Validate verifies whether the given business registration number is mathematically valid.
// Supports both raw 10 digits ("1234567890") and formatted strings ("123-45-67890").
// Performance: Zero allocations on heap.
func (v *BNOValidator) Validate(number string) bool {
	raw := v.extractDigits(number)
	if len(raw) != 10 || raw == "0000000000" {
		return false
	}

	var digits [10]int
	for i := 0; i < 10; i++ {
		ch := raw[i]
		if ch < '0' || ch > '9' {
			return false
		}
		digits[i] = int(ch - '0')
	}

	// 1. Digits 1 to 8: sum += digit * weight
	sum := 0
	for i := 0; i < 8; i++ {
		sum += digits[i] * bnoWeights[i]
	}

	// 2. Digit 9 (weight 5): sum += (digit * 5) / 10 + (digit * 5) % 10
	temp := digits[8] * bnoWeights[8]
	sum += (temp / 10) + (temp % 10)

	// 3. Checksum: (10 - (sum % 10)) % 10 == digit 10
	checksum := (10 - (sum % 10)) % 10
	return checksum == digits[9]
}

// Normalize strips hyphens, spaces, and formatting, returning digits only.
func (v *BNOValidator) Normalize(number string) string {
	return v.extractDigits(number)
}

// Format returns formatted Korean business registration number (XXX-XX-XXXXX).
func (v *BNOValidator) Format(number string) string {
	raw := v.extractDigits(number)
	if len(raw) != 10 {
		return raw
	}
	var sb strings.Builder
	sb.Grow(12)
	sb.WriteString(raw[0:3])
	sb.WriteByte('-')
	sb.WriteString(raw[3:5])
	sb.WriteByte('-')
	sb.WriteString(raw[5:10])
	return sb.String()
}

func (v *BNOValidator) extractDigits(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			sb.WriteByte(c)
		}
	}
	return sb.String()
}
