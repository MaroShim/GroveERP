package handler_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"

	"grove/gateway/router"
)

func TestKRLaborDashboardEndpoints(t *testing.T) {
	h := server.Default(server.WithHostPorts(":0"))
	router.RegisterRoutesWithConfig(h, nil, router.RouterConfig{})

	// 1. Annual leave calculation
	body1 := []byte("hire_date=2024-01-01&target_date=2026-12-16&attendance_rate=0.95")
	w1 := ut.PerformRequest(h.Engine, "POST", "/dashboard/hrm/leave/calc", &ut.Body{Body: bytes.NewBuffer(body1), Len: len(body1)},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"})
	if w1.Result().StatusCode() != http.StatusOK || !strings.Contains(string(w1.Result().Body()), "15.0일") {
		t.Fatalf("expected 200 and 15.0일, got %d: %s", w1.Result().StatusCode(), w1.Result().Body())
	}

	// 2. Overtime + 52h warning
	body2 := []byte("monthly_ordinary_wage=4180000&overtime_minutes=120&night_minutes=60&holiday_minutes=0&weekly_hours=54")
	w2 := ut.PerformRequest(h.Engine, "POST", "/dashboard/hrm/overtime/calc", &ut.Body{Body: bytes.NewBuffer(body2), Len: len(body2)},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"})
	if w2.Result().StatusCode() != http.StatusOK || !strings.Contains(string(w2.Result().Body()), "WARNING: 52h EXCEEDED") {
		t.Fatalf("expected 200 and 52h warning, got %d: %s", w2.Result().StatusCode(), w2.Result().Body())
	}

	// 3. Severance & retirement tax
	body3 := []byte("hire_date=2022-01-01&retire_date=2026-12-16&three_month_wages=12000000&daily_ordinary_wage=135000")
	w3 := ut.PerformRequest(h.Engine, "POST", "/dashboard/payroll/severance/calc", &ut.Body{Body: bytes.NewBuffer(body3), Len: len(body3)},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"})
	if w3.Result().StatusCode() != http.StatusOK || !strings.Contains(string(w3.Result().Body()), "실지급액") {
		t.Fatalf("expected 200 and 실지급액, got %d: %s", w3.Result().StatusCode(), w3.Result().Body())
	}
}
