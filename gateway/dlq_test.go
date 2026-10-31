package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"

	"grove/gateway/handler"
	"grove/gateway/router"
	"grove/internal/event"
	"grove/services/auth"
)

func TestDLQRestAPI(t *testing.T) {
	mb := &mockBridge{}
	dlq := event.NewMemoryDLQManager()

	// 1. Seed two DLQ records
	ctx := context.Background()
	rec1, err := dlq.Isolate(ctx, "grove.events.order.created", []byte(`{"order_id":"ord_01"}`), fmt.Errorf("connection refused"), 3, "trace_01")
	if err != nil {
		t.Fatalf("failed to isolate rec1: %v", err)
	}
	rec2, err := dlq.Isolate(ctx, "grove.events.order.created", []byte(`{"invalid_json"`), fmt.Errorf("unmarshal error: unexpected end of JSON input"), 1, "trace_02")
	if err != nil {
		t.Fatalf("failed to isolate rec2: %v", err)
	}

	jwtSecret := "test-secret-key-32-chars-long-grove!"
	h := server.Default(server.WithHostPorts(":0"))
	router.RegisterRoutesWithConfig(h, mb, router.RouterConfig{
		JWTSecret:  jwtSecret,
		DLQManager: dlq,
	})

	// Helper to issue tokens
	issueToken := func(role string) string {
		payload, _ := json.Marshal(handler.IssueTokenPayload{
			UserID: "usr_test",
			Email:  "test@grove.io",
			Role:   role,
		})
		w := ut.PerformRequest(h.Engine, "POST", "/api/auth/token", &ut.Body{Body: strings.NewReader(string(payload)), Len: len(payload)},
			ut.Header{Key: "Content-Type", Value: "application/json"})
		if w.Result().StatusCode() != http.StatusOK {
			t.Fatalf("failed to issue token: %d", w.Result().StatusCode())
		}
		var resp struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(w.Result().Body(), &resp)
		return "Bearer " + resp.Token
	}

	viewerAuth := issueToken(auth.RoleViewer)
	operatorAuth := issueToken(auth.RoleOperator)
	adminAuth := issueToken(auth.RoleAdmin)

	// Test 1: Unauthenticated GET /api/events/dlq -> 401 Unauthorized
	wNoAuth := ut.PerformRequest(h.Engine, "GET", "/api/events/dlq", nil)
	if wNoAuth.Result().StatusCode() != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated request, got %d", wNoAuth.Result().StatusCode())
	}

	// Test 2: Authenticated GET /api/events/dlq (Viewer) -> 200 OK with 2 records
	wList := ut.PerformRequest(h.Engine, "GET", "/api/events/dlq", nil,
		ut.Header{Key: "Authorization", Value: viewerAuth},
	)
	if wList.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 for GET /api/events/dlq, got %d", wList.Result().StatusCode())
	}
	var records []*event.DeadLetterRecord
	if err := json.Unmarshal(wList.Result().Body(), &records); err != nil {
		t.Fatalf("failed to parse records JSON: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("expected 2 DLQ records, got %d", len(records))
	}

	// Test 3: GET /api/events/dlq/:id -> 200 OK
	wGet := ut.PerformRequest(h.Engine, "GET", "/api/events/dlq/"+rec1.ID, nil,
		ut.Header{Key: "Authorization", Value: viewerAuth},
	)
	if wGet.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 for GET single record, got %d", wGet.Result().StatusCode())
	}
	var singleRec event.DeadLetterRecord
	_ = json.Unmarshal(wGet.Result().Body(), &singleRec)
	if singleRec.ID != rec1.ID {
		t.Fatalf("expected record ID %s, got %s", rec1.ID, singleRec.ID)
	}

	// Test 4: GET /api/events/dlq/non-existent -> 404 Not Found
	wNotFound := ut.PerformRequest(h.Engine, "GET", "/api/events/dlq/dlq_nonexistent", nil,
		ut.Header{Key: "Authorization", Value: viewerAuth},
	)
	if wNotFound.Result().StatusCode() != http.StatusNotFound {
		t.Fatalf("expected 404 for non-existent record, got %d", wNotFound.Result().StatusCode())
	}

	// Test 5: Replay with viewer role -> 403 Forbidden
	wReplayForbidden := ut.PerformRequest(h.Engine, "POST", "/api/events/dlq/"+rec1.ID+"/replay", nil,
		ut.Header{Key: "Authorization", Value: viewerAuth},
	)
	if wReplayForbidden.Result().StatusCode() != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer replay, got %d", wReplayForbidden.Result().StatusCode())
	}

	// Test 6: Replay with operator role -> 200 OK
	wReplayOk := ut.PerformRequest(h.Engine, "POST", "/api/events/dlq/"+rec1.ID+"/replay", nil,
		ut.Header{Key: "Authorization", Value: operatorAuth},
	)
	if wReplayOk.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 for operator replay, got %d (body=%s)", wReplayOk.Result().StatusCode(), wReplayOk.Result().Body())
	}
	var replayedRec event.DeadLetterRecord
	_ = json.Unmarshal(wReplayOk.Result().Body(), &replayedRec)
	if replayedRec.Status != event.DLQStatusReplayed {
		t.Fatalf("expected status REPLAYED, got %s", replayedRec.Status)
	}

	// Test 7: Purge with operator role -> 403 Forbidden (requires admin)
	wPurgeForbidden := ut.PerformRequest(h.Engine, "DELETE", "/api/events/dlq", nil,
		ut.Header{Key: "Authorization", Value: operatorAuth},
	)
	if wPurgeForbidden.Result().StatusCode() != http.StatusForbidden {
		t.Fatalf("expected 403 for operator purge, got %d", wPurgeForbidden.Result().StatusCode())
	}

	// Test 8: Purge with admin role -> 200 OK
	wPurgeOk := ut.PerformRequest(h.Engine, "DELETE", "/api/events/dlq", nil,
		ut.Header{Key: "Authorization", Value: adminAuth},
	)
	if wPurgeOk.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 for admin purge, got %d", wPurgeOk.Result().StatusCode())
	}

	// Test 9: Verify list is empty after purge
	wListAfter := ut.PerformRequest(h.Engine, "GET", "/api/events/dlq", nil,
		ut.Header{Key: "Authorization", Value: adminAuth},
	)
	if wListAfter.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 for GET after purge, got %d", wListAfter.Result().StatusCode())
	}
	var recordsAfter []*event.DeadLetterRecord
	_ = json.Unmarshal(wListAfter.Result().Body(), &recordsAfter)
	if len(recordsAfter) != 0 {
		t.Fatalf("expected 0 DLQ records after purge, got %d", len(recordsAfter))
	}

	// Keep rec2 referenced so compiler doesn't complain
	_ = rec2
}

func TestDLQDashboardEndpoints(t *testing.T) {
	mb := &mockBridge{}
	dlq := event.NewMemoryDLQManager()

	ctx := context.Background()
	rec, err := dlq.Isolate(ctx, "grove.events.billing.invoiced", []byte(`{"invoice_id":"inv_99"}`), fmt.Errorf("billing db unavailable"), 2, "trace_dlq_ui")
	if err != nil {
		t.Fatalf("failed to isolate record: %v", err)
	}

	h := server.Default(server.WithHostPorts(":0"))
	router.RegisterRoutesWithConfig(h, mb, router.RouterConfig{
		DLQManager: dlq,
	})

	// Test 1: Full dashboard Index rendering contains DLQ panel (tab=events)
	wIndex := ut.PerformRequest(h.Engine, "GET", "/dashboard?tab=events", nil)
	if wIndex.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 for /dashboard?tab=events, got %d", wIndex.Result().StatusCode())
	}
	indexBody := string(wIndex.Result().Body())
	if !strings.Contains(indexBody, "[DLQ.06] Dead Letter Queue") {
		t.Fatal("expected dashboard to contain DLQ section title")
	}
	if !strings.Contains(indexBody, rec.ID) {
		t.Fatalf("expected dashboard to contain trapped record ID %s", rec.ID)
	}

	// Test 2: Badge partial endpoint -> 200 OK with badge count 1
	wBadge := ut.PerformRequest(h.Engine, "GET", "/dashboard/events/dlq/badge", nil)
	if wBadge.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 for /dashboard/events/dlq/badge, got %d", wBadge.Result().StatusCode())
	}
	badgeBody := string(wBadge.Result().Body())
	if !strings.Contains(badgeBody, "dlq-badge") {
		t.Fatal("expected badge HTML to contain dlq-badge ID")
	}
	if !strings.Contains(badgeBody, "[DLQ: 1 ALERT]") {
		t.Fatalf("expected badge [DLQ: 1 ALERT], got %s", badgeBody)
	}

	// Test 3: Table partial endpoint -> 200 OK with record row
	wTable := ut.PerformRequest(h.Engine, "GET", "/dashboard/events/dlq", nil)
	if wTable.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 for /dashboard/events/dlq, got %d", wTable.Result().StatusCode())
	}
	tableBody := string(wTable.Result().Body())
	if !strings.Contains(tableBody, "dlq-table-wrapper") {
		t.Fatal("expected table HTML to contain dlq-table-wrapper ID")
	}
	if !strings.Contains(tableBody, rec.ID) {
		t.Fatalf("expected table to contain record ID %s", rec.ID)
	}

	// Test 4: Replay via Dashboard UI POST -> 200 OK, re-renders table with REPLAYED
	wReplay := ut.PerformRequest(h.Engine, "POST", "/dashboard/events/dlq/"+rec.ID+"/replay", nil)
	if wReplay.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 for dashboard replay, got %d", wReplay.Result().StatusCode())
	}
	replayBody := string(wReplay.Result().Body())
	if !strings.Contains(replayBody, "REPLAYED") {
		t.Fatalf("expected table to show REPLAYED status, got %s", replayBody)
	}

	// Test 5: Purge via Dashboard UI POST -> 200 OK, returns empty state
	wPurge := ut.PerformRequest(h.Engine, "POST", "/dashboard/events/dlq/purge", nil)
	if wPurge.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 for dashboard purge, got %d", wPurge.Result().StatusCode())
	}
	purgeBody := string(wPurge.Result().Body())
	if !strings.Contains(purgeBody, "No dead-lettered messages") {
		t.Fatalf("expected empty table message, got %s", purgeBody)
	}

	// Test 6: Badge count after purge is 0
	wBadgeAfter := ut.PerformRequest(h.Engine, "GET", "/dashboard/events/dlq/badge", nil)
	if wBadgeAfter.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 for badge after purge, got %d", wBadgeAfter.Result().StatusCode())
	}
	badgeAfterBody := string(wBadgeAfter.Result().Body())
	if !strings.Contains(badgeAfterBody, "[DLQ: 0 CLEAN]") {
		t.Fatalf("expected badge [DLQ: 0 CLEAN] after purge, got %s", badgeAfterBody)
	}
}
