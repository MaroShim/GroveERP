package kr

import (
	"testing"
	"time"
)

func TestCalculateAnnualLeave(t *testing.T) {
	hire := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

	// 1. Under 1 year: 5 completed months -> 5 days
	res, err := CalculateAnnualLeave(hire, time.Date(2025, 6, 15, 0, 0, 0, 0, time.UTC), 1.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.AccruedDays != 5 || res.RuleApplied != "UNDER_1_YEAR_MONTHLY" {
		t.Fatalf("got %+v, want 5 days UNDER_1_YEAR_MONTHLY", res)
	}

	// 2. 1 year completed with >=80% attendance -> 15 days
	res1, err := CalculateAnnualLeave(hire, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 0.90)
	if err != nil || res1.AccruedDays != 15 {
		t.Fatalf("expected 15 days at 1yr, got %+v (err=%v)", res1, err)
	}

	// 3. 3 years completed -> 16 days; 25 years -> capped at 25 days
	res3, _ := CalculateAnnualLeave(hire, time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC), 1.0)
	if res3.AccruedDays != 16 {
		t.Fatalf("expected 16 days at 3yr, got %v", res3.AccruedDays)
	}
	res25, _ := CalculateAnnualLeave(hire, time.Date(2050, 1, 1, 0, 0, 0, 0, time.UTC), 1.0)
	if res25.AccruedDays != 25 {
		t.Fatalf("expected 25 day cap at 25yr, got %v", res25.AccruedDays)
	}

	// 4. Error boundaries
	if _, err := CalculateAnnualLeave(hire, time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC), 1.0); err == nil {
		t.Fatal("expected error when target_date < hire_date")
	}
	if _, err := CalculateAnnualLeave(hire, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 1.5); err == nil {
		t.Fatal("expected error when attendance_rate > 1.0")
	}
}

func TestCalculateOvertimePay(t *testing.T) {
	res, err := CalculateOvertimePay(OvertimeInput{
		MonthlyOrdinaryWage:  4180000, // 20,000 KRW/hr @ 209h
		OvertimeMinutes:      120,     // 2h * 20,000 * 1.5 = 60,000
		NightMinutes:         60,      // 1h * 20,000 * 0.5 = 10,000
		HolidayMinutes:       60,      // 1h * 20,000 * 1.5 = 30,000
		HolidayOver8hMinutes: 60,      // 1h * 20,000 * 2.0 = 40,000
		WeeklyTotalMinutes:   54 * 60, // > 52h
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.HourlyOrdinaryWage != 20000 {
		t.Fatalf("expected 20000 hourly wage, got %d", res.HourlyOrdinaryWage)
	}
	if res.TotalPremiumPay != 140000 {
		t.Fatalf("expected 140000 total premium pay, got %d", res.TotalPremiumPay)
	}
	if !res.Weekly52hExceeded {
		t.Fatal("expected Weekly52hExceeded=true for 54h")
	}

	if _, err := CalculateOvertimePay(OvertimeInput{MonthlyOrdinaryWage: -1}); err == nil {
		t.Fatal("expected error on negative wage")
	}
}

func TestCalculateSeverance(t *testing.T) {
	hire := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

	// 1. 364 days -> not eligible
	inelig, err := CalculateSeverance(SeveranceInput{
		HireDate:             hire,
		RetireDate:           time.Date(2024, 12, 30, 0, 0, 0, 0, time.UTC),
		ThreeMonthTotalWages: 9000000,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if inelig.Eligible || inelig.GrossSeverance != 0 {
		t.Fatalf("expected ineligible at 364 days, got %+v", inelig)
	}

	// 2. Ordinary wage floor applied when DailyOrdinaryWage > DailyAverageWage
	elig, err := CalculateSeverance(SeveranceInput{
		HireDate:             time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC),
		RetireDate:           time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), // ~5 yrs (1826 days)
		ThreeMonthTotalWages: 9000000,                                   // 100,000/day avg
		ThreeMonthTotalDays:  90,
		DailyOrdinaryWage:    120000, // floor overrides 100,000
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !elig.Eligible || elig.AppliedDailyWage != 120000 {
		t.Fatalf("expected ordinary wage floor 120000, got %+v", elig)
	}
	if elig.GrossSeverance <= 0 || elig.NetSeverance <= 0 || elig.NetSeverance > elig.GrossSeverance {
		t.Fatalf("invalid severance calculation: %+v", elig)
	}
}
