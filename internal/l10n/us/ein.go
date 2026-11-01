package us

import (
	"strings"

	"grove/internal/l10n"
)

// validPrefixes holds a lookup table for official IRS Campus and Online EIN prefixes.
// Sources: IRS Publication 1635 (Understanding Your EIN).
var validPrefixes = [100]bool{
	// Brookhaven
	1: true, 2: true, 3: true, 4: true, 5: true, 6: true, 11: true, 13: true, 14: true, 16: true,
	21: true, 22: true, 23: true, 25: true, 34: true, 51: true, 52: true, 54: true, 55: true,
	56: true, 57: true, 58: true, 59: true, 65: true,

	// Andover
	10: true, 12: true,

	// Fresno
	15: true, 24: true,

	// Internet / Online Applications
	20: true, 26: true, 27: true, 45: true, 46: true, 47: true,
	81: true, 82: true, 83: true, 84: true, 85: true, 86: true, 87: true, 88: true,

	// Cincinnati
	30: true, 32: true, 35: true, 36: true, 37: true, 38: true, 61: true,

	// Small Business Administration
	31: true,

	// Philadelphia
	33: true, 39: true, 41: true, 42: true, 43: true, 48: true, 62: true, 63: true, 64: true,
	66: true, 68: true, 71: true, 73: true, 74: true, 75: true, 77: true, 89: true, 91: true,
	92: true, 93: true, 98: true, 99: true,

	// Kansas City
	40: true, 44: true,

	// Atlanta
	60: true, 67: true,

	// Austin
	72: true, 76: true,

	// Ogden
	80: true, 90: true,

	// Memphis
	94: true, 95: true,
}

// EINValidator validates US Employer Identification Numbers (IRS Federal Tax IDs).
type EINValidator struct{}

// NewEINValidator constructs an EINValidator.
func NewEINValidator() *EINValidator {
	return &EINValidator{}
}

// Ensure EINValidator implements l10n.BusinessNumberValidator.
var _ l10n.BusinessNumberValidator = (*EINValidator)(nil)

// Validate checks whether a given string is a valid 9-digit US EIN with a recognized IRS prefix.
func (v *EINValidator) Validate(number string) bool {
	raw := cleanEIN(number)
	if len(raw) != 9 || raw == "000000000" {
		return false
	}

	for i := 0; i < 9; i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return false
		}
	}

	prefix := int(raw[0]-'0')*10 + int(raw[1]-'0')
	return validPrefixes[prefix]
}

// Normalize strips non-digit formatting and returns canonical "XX-XXXXXXX" format.
func (v *EINValidator) Normalize(number string) string {
	raw := cleanEIN(number)
	if len(raw) != 9 {
		return strings.TrimSpace(number)
	}
	return raw[:2] + "-" + raw[2:]
}

func cleanEIN(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			b.WriteByte(c)
		}
	}
	return b.String()
}
