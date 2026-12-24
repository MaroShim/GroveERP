package kr

import (
	"testing"
	"time"
)

func FuzzCalculateAnnualLeaveAndOvertimeAndSeverance(f *testing.F) {
	f.Add(int64(365), int64(4180000), 120, 60, 0, int64(12000000), int64(135000))
	f.Add(int64(100), int64(3000000), 0, 0, 60, int64(9000000), int64(100000))

	f.Fuzz(func(t *testing.T, serviceDays int64, monthlyWage int64, otMins int, nightMins int, holMins int, threeMoWages int64, dailyOrd int64) {
		if serviceDays < 0 || serviceDays > 20000 {
			return
		}
		hire := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		target := hire.AddDate(0, 0, int(serviceDays))

		leaveRes, err := CalculateAnnualLeave(hire, target, 0.95)
		if err == nil {
			if leaveRes.AccruedDays < 0 || leaveRes.AccruedDays > AnnualLeaveMaxDays {
				t.Fatalf("accrued days out of bounds: %+v", leaveRes)
			}
		}

		otRes, err := CalculateOvertimePay(OvertimeInput{
			MonthlyOrdinaryWage: monthlyWage,
			OvertimeMinutes:     otMins,
			NightMinutes:        nightMins,
			HolidayMinutes:      holMins,
		})
		if err == nil && otRes.TotalPremiumPay < 0 {
			t.Fatalf("negative total premium pay: %+v", otRes)
		}

		sevRes, err := CalculateSeverance(SeveranceInput{
			HireDate:             hire,
			RetireDate:           target,
			ThreeMonthTotalWages: threeMoWages,
			ThreeMonthTotalDays:  90,
			DailyOrdinaryWage:    dailyOrd,
		})
		if err == nil && sevRes.Eligible {
			if sevRes.NetSeverance < 0 || sevRes.NetSeverance > sevRes.GrossSeverance {
				t.Fatalf("invalid severance net vs gross: %+v", sevRes)
			}
			if sevRes.NetSeverance+sevRes.IncomeTax+sevRes.LocalIncomeTax != sevRes.GrossSeverance {
				t.Fatalf("severance accounting identity broken: %+v", sevRes)
			}
		}
	})
}
