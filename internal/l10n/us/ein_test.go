package us

import (
	"testing"
)

func TestEINValidator_Validate(t *testing.T) {
	v := NewEINValidator()

	tests := []struct {
		name     string
		number   string
		expected bool
	}{
		// Real Fortune 500 US Corporate EINs
		{"Valid Google LLC", "77-0493581", true},
		{"Valid Apple Inc", "94-2404110", true},
		{"Valid Microsoft Corp", "91-1144442", true},
		{"Valid Amazon.com Inc", "91-1646860", true},
		{"Valid IBM", "13-0871985", true},
		{"Valid Tesla Inc", "91-2196628", true},
		{"Valid Meta Platforms", "20-1665019", true},
		{"Valid Unformatted Digits", "770493581", true},
		{"Valid Leading and Trailing Spaces", "  94-2404110  ", true},

		// Invalid Cases
		{"Invalid All Zeros", "00-0000000", false},
		{"Invalid Unassigned Prefix 00", "00-1234567", false},
		{"Invalid Unassigned Prefix 07", "07-1234567", false},
		{"Invalid Unassigned Prefix 08", "08-1234567", false},
		{"Invalid Unassigned Prefix 09", "09-1234567", false},
		{"Invalid Unassigned Prefix 17", "17-1234567", false},
		{"Invalid Unassigned Prefix 18", "18-1234567", false},
		{"Invalid Unassigned Prefix 19", "19-1234567", false},
		{"Invalid Unassigned Prefix 28", "28-1234567", false},
		{"Invalid Unassigned Prefix 29", "29-1234567", false},
		{"Invalid Unassigned Prefix 70", "70-1234567", false},
		{"Invalid Unassigned Prefix 78", "78-1234567", false},
		{"Invalid Unassigned Prefix 79", "79-1234567", false},
		{"Invalid Too Short", "77-04935", false},
		{"Invalid Too Long", "77-04935810", false},
		{"Invalid Alphabet Characters", "77-ABCD581", false},
		{"Invalid Empty String", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := v.Validate(tt.number)
			if got != tt.expected {
				t.Errorf("Validate(%q) = %v; want %v", tt.number, got, tt.expected)
			}
		})
	}
}

func TestEINValidator_Normalize(t *testing.T) {
	v := NewEINValidator()

	tests := []struct {
		input    string
		expected string
	}{
		{"770493581", "77-0493581"},
		{"77-0493581", "77-0493581"},
		{" 94 2404110 ", "94-2404110"},
		{"invalid", "invalid"},
	}

	for _, tt := range tests {
		got := v.Normalize(tt.input)
		if got != tt.expected {
			t.Errorf("Normalize(%q) = %q; want %q", tt.input, got, tt.expected)
		}
	}
}
