package handler

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"

	"grove/internal/l10n/kr"
)

// CalculateAnnualLeaveUI handles POST /dashboard/hrm/leave/calc (Article 60 LSA).
func (h *DashboardHandler) CalculateAnnualLeaveUI(_ context.Context, c *app.RequestContext) {
	hireStr := strings.TrimSpace(string(c.PostForm("hire_date")))
	targetStr := strings.TrimSpace(string(c.PostForm("target_date")))
	rateStr := strings.TrimSpace(string(c.PostForm("attendance_rate")))

	hireDate, err := time.Parse("2006-01-02", hireStr)
	if err != nil {
		c.String(http.StatusOK, `<div class="alert alert-error">Invalid hire_date (expected YYYY-MM-DD).</div>`)
		return
	}
	targetDate := time.Now()
	if targetStr != "" {
		targetDate, err = time.Parse("2006-01-02", targetStr)
		if err != nil {
			c.String(http.StatusOK, `<div class="alert alert-error">Invalid target_date (expected YYYY-MM-DD).</div>`)
			return
		}
	}
	attRate := 1.0
	if rateStr != "" {
		if parsed, pErr := strconv.ParseFloat(rateStr, 64); pErr == nil {
			attRate = parsed
		}
	}

	res, err := kr.CalculateAnnualLeave(hireDate, targetDate, attRate)
	if err != nil {
		c.String(http.StatusOK, fmt.Sprintf(`<div class="alert alert-error">%s</div>`, template.HTMLEscapeString(err.Error())))
		return
	}
	c.String(http.StatusOK, fmt.Sprintf(
		`<div class="alert alert-success">연차 산정 결과: 근속 <strong>%d년</strong> | 발생 연차 <strong>%.1f일</strong> <span style="color: var(--text-dim);">(%s)</span></div>`,
		res.ServiceYears, res.AccruedDays, template.HTMLEscapeString(res.RuleApplied),
	))
}

// CalculateOvertimeUI handles POST /dashboard/hrm/overtime/calc (Article 53/56 LSA).
func (h *DashboardHandler) CalculateOvertimeUI(_ context.Context, c *app.RequestContext) {
	wage, _ := strconv.ParseInt(strings.TrimSpace(string(c.PostForm("monthly_ordinary_wage"))), 10, 64)
	otMin, _ := strconv.Atoi(strings.TrimSpace(string(c.PostForm("overtime_minutes"))))
	nightMin, _ := strconv.Atoi(strings.TrimSpace(string(c.PostForm("night_minutes"))))
	holMin, _ := strconv.Atoi(strings.TrimSpace(string(c.PostForm("holiday_minutes"))))
	weeklyHrs, _ := strconv.Atoi(strings.TrimSpace(string(c.PostForm("weekly_hours"))))

	res, err := kr.CalculateOvertimePay(kr.OvertimeInput{
		MonthlyOrdinaryWage: wage,
		OvertimeMinutes:     otMin,
		NightMinutes:        nightMin,
		HolidayMinutes:      holMin,
		WeeklyTotalMinutes:  weeklyHrs * 60,
	})
	if err != nil {
		c.String(http.StatusOK, fmt.Sprintf(`<div class="alert alert-error">%s</div>`, template.HTMLEscapeString(err.Error())))
		return
	}
	warnBadge := `<span class="badge badge-success">52h OK</span>`
	if res.Weekly52hExceeded {
		warnBadge = `<span class="badge badge-danger">WARNING: 52h EXCEEDED</span>`
	}
	c.String(http.StatusOK, fmt.Sprintf(
		`<div class="alert alert-success">통상시급: <strong>₩%d</strong> | 연장: ₩%d | 야간: ₩%d | 휴일: ₩%d | 합계 가산수당: <strong>₩%d</strong> %s</div>`,
		res.HourlyOrdinaryWage, res.OvertimePay, res.NightPay, res.HolidayPay, res.TotalPremiumPay, warnBadge,
	))
}

// CalculateSeveranceUI handles POST /dashboard/payroll/severance/calc (Korean Severance & Tax).
func (h *DashboardHandler) CalculateSeveranceUI(_ context.Context, c *app.RequestContext) {
	hireStr := strings.TrimSpace(string(c.PostForm("hire_date")))
	retireStr := strings.TrimSpace(string(c.PostForm("retire_date")))
	threeMonthWages, _ := strconv.ParseInt(strings.TrimSpace(string(c.PostForm("three_month_wages"))), 10, 64)
	dailyOrdWage, _ := strconv.ParseInt(strings.TrimSpace(string(c.PostForm("daily_ordinary_wage"))), 10, 64)

	hireDate, err := time.Parse("2006-01-02", hireStr)
	if err != nil {
		c.String(http.StatusOK, `<div class="alert alert-error">Invalid hire_date (expected YYYY-MM-DD).</div>`)
		return
	}
	retireDate, err := time.Parse("2006-01-02", retireStr)
	if err != nil {
		c.String(http.StatusOK, `<div class="alert alert-error">Invalid retire_date (expected YYYY-MM-DD).</div>`)
		return
	}

	res, err := kr.CalculateSeverance(kr.SeveranceInput{
		HireDate:             hireDate,
		RetireDate:           retireDate,
		ThreeMonthTotalWages: threeMonthWages,
		ThreeMonthTotalDays:  90,
		DailyOrdinaryWage:    dailyOrdWage,
	})
	if err != nil {
		c.String(http.StatusOK, fmt.Sprintf(`<div class="alert alert-error">%s</div>`, template.HTMLEscapeString(err.Error())))
		return
	}
	if !res.Eligible {
		c.String(http.StatusOK, fmt.Sprintf(
			`<div class="alert alert-error">퇴직금 미대상: 계속근로일수 %d일 (1년 / 365일 미만)</div>`,
			res.ServiceDays,
		))
		return
	}
	c.String(http.StatusOK, fmt.Sprintf(
		`<div class="alert alert-success">근속 %d일 (%d년) | 적용 1일임금: ₩%d (평균 ₩%d) | 퇴직금 총액: <strong>₩%d</strong> | 퇴직소득세: ₩%d | 지방소득세: ₩%d | 실지급액: <strong>₩%d</strong></div>`,
		res.ServiceDays, res.ServiceYears, res.AppliedDailyWage, res.DailyAverageWage, res.GrossSeverance, res.IncomeTax, res.LocalIncomeTax, res.NetSeverance,
	))
}
