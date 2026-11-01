package kr_test

import (
	"testing"

	"grove/internal/l10n/kr"
)

func TestBNOValidator_Validate(t *testing.T) {
	v := kr.NewBNOValidator()

	// Real valid Korean Enterprise Business Registration Numbers (국세청 사업자등록번호)
	validCases := []struct {
		name string
		bno  string
	}{
		{"Samsung Electronics", "124-81-00998"},
		{"Kakao", "120-81-47521"},
		{"Naver", "220-81-62517"},
		{"Coupang", "120-88-00767"},
		{"LG Electronics", "107-86-14075"},
		{"Raw Digits Without Hyphen", "1248100998"},
	}

	for _, tc := range validCases {
		t.Run("Valid_"+tc.name, func(t *testing.T) {
			if !v.Validate(tc.bno) {
				t.Errorf("expected %s (%s) to be valid, got false", tc.name, tc.bno)
			}
		})
	}

	// Invalid cases
	invalidCases := []struct {
		name string
		bno  string
	}{
		{"Empty String", ""},
		{"Too Short", "123-45"},
		{"Too Long", "123-45-678901"},
		{"Letters Included", "124-81-0099A"},
		{"Wrong Checksum", "124-81-00999"},
		{"All Zeros", "000-00-00000"},
	}

	for _, tc := range invalidCases {
		t.Run("Invalid_"+tc.name, func(t *testing.T) {
			if v.Validate(tc.bno) {
				t.Errorf("expected %s (%s) to be invalid, got true", tc.name, tc.bno)
			}
		})
	}
}

func TestBNOValidator_NormalizeAndFormat(t *testing.T) {
	v := kr.NewBNOValidator()

	raw := v.Normalize("124-81-00998")
	if raw != "1248100998" {
		t.Errorf("expected normalized '1248100998', got %s", raw)
	}

	formatted := v.Format("1248100998")
	if formatted != "124-81-00998" {
		t.Errorf("expected formatted '124-81-00998', got %s", formatted)
	}

	invalidLenFormatted := v.Format("123")
	if invalidLenFormatted != "123" {
		t.Errorf("expected unformatted pass-through for invalid length, got %s", invalidLenFormatted)
	}
}
