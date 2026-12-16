package kr

import (
	"errors"
	"math"
	"time"
)

const (
	// DefaultMonthlyBaseHours is the statutory Korean monthly ordinary working hours (40h + 8h weekly holiday * 4.345w ≈ 209h).
	DefaultMonthlyBaseHours = 209

	// WeeklyMaxMinutes is the statutory Korean 52-hour weekly working limit in minutes.
	WeeklyMaxMinutes = 52 * 60

	// AnnualLeaveMaxDays is the statutory cap under Article 60 of the Labor Standards Act.
	AnnualLeaveMaxDays = 25.0
)

// AnnualLeaveResult holds statutory Korean annual paid leave entitlement.
type AnnualLeaveResult struct {
	ServiceYears int
	AccruedDays  float64
	RuleApplied  string
}

// CalculateAnnualLeave computes annual paid leave under Article 60 of the Korean Labor Standards Act.
func CalculateAnnualLeave(hireDate, targetDate time.Time, attendanceRate float64) (AnnualLeaveResult, error) {
	if targetDate.Before(hireDate) {
		return AnnualLeaveResult{}, errors.New("target_date cannot be before hire_date")
	}
	if attendanceRate < 0 || attendanceRate > 1.0 {
		return AnnualLeaveResult{}, errors.New("attendance_rate must be between 0.0 and 1.0")
	}

	h := time.Date(hireDate.Year(), hireDate.Month(), hireDate.Day(), 0, 0, 0, 0, time.UTC)
	t := time.Date(targetDate.Year(), targetDate.Month(), targetDate.Day(), 0, 0, 0, 0, time.UTC)

	years := t.Year() - h.Year()
	if t.Month() < h.Month() || (t.Month() == h.Month() && t.Day() < h.Day()) {
		years--
	}

	months := (t.Year()-h.Year())*12 + int(t.Month()-h.Month())
	if t.Day() < h.Day() {
		months--
	}
	if months < 0 {
		months = 0
	}

	if years < 1 {
		days := months
		if days > 11 {
			days = 11
		}
		return AnnualLeaveResult{
			ServiceYears: 0,
			AccruedDays:  float64(days),
			RuleApplied:  "UNDER_1_YEAR_MONTHLY",
		}, nil
	}

	if attendanceRate < 0.80 {
		days := int(math.Floor(attendanceRate * 12))
		if days > 11 {
			days = 11
		}
		return AnnualLeaveResult{
			ServiceYears: years,
			AccruedDays:  float64(days),
			RuleApplied:  "UNDER_80PCT_MONTHLY",
		}, nil
	}

	extra := (years - 1) / 2
	total := 15 + extra
	if float64(total) > AnnualLeaveMaxDays {
		total = int(AnnualLeaveMaxDays)
	}
	return AnnualLeaveResult{
		ServiceYears: years,
		AccruedDays:  float64(total),
		RuleApplied:  "STANDARD_15_PLUS_BIENNIAL",
	}, nil
}

// CalculateUnusedLeaveAllowance computes cash compensation for unused annual leave days.
func CalculateUnusedLeaveAllowance(dailyOrdinaryWage int64, remainingDays float64) (int64, error) {
	if dailyOrdinaryWage < 0 || remainingDays < 0 {
		return 0, errors.New("daily_ordinary_wage and remaining_days must be non-negative")
	}
	return int64(math.Round(float64(dailyOrdinaryWage) * remainingDays)), nil
}

// OvertimeInput contains inputs for Korean statutory overtime, night, and holiday premium pay.
type OvertimeInput struct {
	MonthlyOrdinaryWage  int64
	MonthlyBaseHours     int
	OvertimeMinutes      int
	NightMinutes         int
	HolidayMinutes       int
	HolidayOver8hMinutes int
	WeeklyTotalMinutes   int
}

// OvertimeResult holds computed ordinary hourly wage, statutory premiums, and 52h limit status.
type OvertimeResult struct {
	HourlyOrdinaryWage int64
	OvertimePay        int64
	NightPay           int64
	HolidayPay         int64
	TotalPremiumPay    int64
	Weekly52hExceeded  bool
}

// CalculateOvertimePay computes statutory 1.5x/0.5x/2.0x premium pay and checks the 52h weekly cap.
func CalculateOvertimePay(input OvertimeInput) (OvertimeResult, error) {
	if input.MonthlyOrdinaryWage < 0 ||
		input.OvertimeMinutes < 0 ||
		input.NightMinutes < 0 ||
		input.HolidayMinutes < 0 ||
		input.HolidayOver8hMinutes < 0 ||
		input.WeeklyTotalMinutes < 0 {
		return OvertimeResult{}, errors.New("wages and minutes must be non-negative")
	}
	baseHours := input.MonthlyBaseHours
	if baseHours <= 0 {
		baseHours = DefaultMonthlyBaseHours
	}

	hourly := int64(math.Round(float64(input.MonthlyOrdinaryWage) / float64(baseHours)))
	overtimePay := int64(math.Round(float64(hourly) * 1.5 * float64(input.OvertimeMinutes) / 60.0))
	nightPay := int64(math.Round(float64(hourly) * 0.5 * float64(input.NightMinutes) / 60.0))
	holidayPay := int64(math.Round(float64(hourly)*1.5*float64(input.HolidayMinutes)/60.0)) +
		int64(math.Round(float64(hourly)*2.0*float64(input.HolidayOver8hMinutes)/60.0))

	return OvertimeResult{
		HourlyOrdinaryWage: hourly,
		OvertimePay:        overtimePay,
		NightPay:           nightPay,
		HolidayPay:         holidayPay,
		TotalPremiumPay:    overtimePay + nightPay + holidayPay,
		Weekly52hExceeded:  input.WeeklyTotalMinutes > WeeklyMaxMinutes,
	}, nil
}

// SeveranceInput contains inputs for Korean statutory severance and retirement income tax.
type SeveranceInput struct {
	HireDate             time.Time
	RetireDate           time.Time
	ThreeMonthTotalWages int64
	ThreeMonthTotalDays  int
	DailyOrdinaryWage    int64
}

// SeveranceResult holds severance entitlement, average/ordinary floor wage, tax, and net payout.
type SeveranceResult struct {
	Eligible         bool
	ServiceDays      int
	ServiceYears     int
	DailyAverageWage int64
	AppliedDailyWage int64
	GrossSeverance   int64
	IncomeTax        int64
	LocalIncomeTax   int64
	NetSeverance     int64
}

// CalculateSeverance computes statutory severance pay (with ordinary wage floor) and retirement income tax.
func CalculateSeverance(input SeveranceInput) (SeveranceResult, error) {
	if input.RetireDate.Before(input.HireDate) {
		return SeveranceResult{}, errors.New("retire_date cannot be before hire_date")
	}
	if input.ThreeMonthTotalWages < 0 || input.DailyOrdinaryWage < 0 {
		return SeveranceResult{}, errors.New("wages must be non-negative")
	}

	h := time.Date(input.HireDate.Year(), input.HireDate.Month(), input.HireDate.Day(), 0, 0, 0, 0, time.UTC)
	r := time.Date(input.RetireDate.Year(), input.RetireDate.Month(), input.RetireDate.Day(), 0, 0, 0, 0, time.UTC)
	serviceDays := int(r.Sub(h).Hours() / 24)
	if serviceDays < 365 {
		return SeveranceResult{
			Eligible:    false,
			ServiceDays: serviceDays,
		}, nil
	}

	threeMonthDays := input.ThreeMonthTotalDays
	if threeMonthDays <= 0 {
		threeMonthDays = 90
	}

	avgWage := int64(math.Round(float64(input.ThreeMonthTotalWages) / float64(threeMonthDays)))
	appliedWage := avgWage
	if input.DailyOrdinaryWage > appliedWage {
		appliedWage = input.DailyOrdinaryWage
	}

	gross := int64(math.Round(float64(appliedWage) * 30.0 * (float64(serviceDays) / 365.0)))
	serviceYears := (serviceDays + 364) / 365

	incomeTax := calculateRetirementIncomeTax(gross, serviceYears)
	localTax := truncate10(incomeTax / 10)
	net := gross - incomeTax - localTax

	return SeveranceResult{
		Eligible:         true,
		ServiceDays:      serviceDays,
		ServiceYears:     serviceYears,
		DailyAverageWage: avgWage,
		AppliedDailyWage: appliedWage,
		GrossSeverance:   gross,
		IncomeTax:        incomeTax,
		LocalIncomeTax:   localTax,
		NetSeverance:     net,
	}, nil
}

func calculateRetirementIncomeTax(gross int64, serviceYears int) int64 {
	if gross <= 0 || serviceYears <= 0 {
		return 0
	}

	y := int64(serviceYears)
	var yearDed int64
	switch {
	case y <= 5:
		yearDed = 1000000 * y
	case y <= 10:
		yearDed = 5000000 + 2000000*(y-5)
	case y <= 20:
		yearDed = 15000000 + 2500000*(y-10)
	default:
		yearDed = 40000000 + 3000000*(y-20)
	}

	netAfterYear := gross - yearDed
	if netAfterYear <= 0 {
		return 0
	}

	converted := (netAfterYear * 12) / y
	var convDed int64
	switch {
	case converted <= 8000000:
		convDed = converted
	case converted <= 70000000:
		convDed = 8000000 + int64(float64(converted-8000000)*0.60)
	case converted <= 100000000:
		convDed = 45200000 + int64(float64(converted-70000000)*0.55)
	case converted <= 300000000:
		convDed = 61700000 + int64(float64(converted-100000000)*0.45)
	default:
		convDed = 151700000 + int64(float64(converted-300000000)*0.35)
	}

	taxBase := converted - convDed
	if taxBase <= 0 {
		return 0
	}

	var convTax float64
	switch {
	case taxBase <= 14000000:
		convTax = float64(taxBase) * 0.06
	case taxBase <= 50000000:
		convTax = float64(taxBase)*0.15 - 1260000
	case taxBase <= 88000000:
		convTax = float64(taxBase)*0.24 - 5760000
	case taxBase <= 150000000:
		convTax = float64(taxBase)*0.35 - 15440000
	case taxBase <= 300000000:
		convTax = float64(taxBase)*0.38 - 19940000
	case taxBase <= 500000000:
		convTax = float64(taxBase)*0.40 - 25940000
	case taxBase <= 1000000000:
		convTax = float64(taxBase)*0.42 - 35940000
	default:
		convTax = float64(taxBase)*0.45 - 65940000
	}

	if convTax <= 0 {
		return 0
	}
	return truncate10(int64((convTax * float64(y)) / 12.0))
}
