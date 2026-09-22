package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHasRole(t *testing.T) {
	tests := []struct {
		userRole     string
		allowedRoles []string
		expected     bool
	}{
		{RoleAdmin, []string{RoleViewer}, true},
		{RoleAdmin, []string{RoleOperator}, true},
		{RoleOperator, []string{RoleOperator, RoleAdmin}, true},
		{RoleOperator, []string{RoleAdmin}, false},
		{RoleViewer, []string{RoleOperator}, false},
		{RoleViewer, []string{RoleViewer}, true},
	}

	for _, tc := range tests {
		got := HasRole(tc.userRole, tc.allowedRoles...)
		if got != tc.expected {
			t.Errorf("HasRole(%q, %v) = %v; want %v", tc.userRole, tc.allowedRoles, got, tc.expected)
		}
	}
}

func TestInProcessAuthProvider(t *testing.T) {
	jwtSecret := "test-jwt-secret-key-32-chars-long"
	serverSecret := "test-server-salt-key-999"
	provider := NewInProcessAuthProvider(jwtSecret, serverSecret)
	ctx := context.Background()

	// 1. Plain text password login (Admin)
	claims, token, err := provider.Authenticate(ctx, "admin@grove.io", "grove1234!")
	if err != nil {
		t.Fatalf("unexpected error for admin login: %v", err)
	}
	if claims.Role != RoleAdmin || claims.UserID != "usr_admin" {
		t.Errorf("unexpected claims: %+v", claims)
	}
	if token == "" {
		t.Errorf("expected non-empty token")
	}

	// 2. Client-side pre-hash login (WebCrypto SHA-256)
	clientHash := ComputeClientHash("admin@grove.io", "grove1234!")
	claims2, token2, err := provider.Authenticate(ctx, "admin@grove.io", clientHash)
	if err != nil {
		t.Fatalf("unexpected error for pre-hash admin login: %v", err)
	}
	if claims2.UserID != "usr_admin" || token2 == "" {
		t.Errorf("unexpected claims or token for pre-hash login")
	}

	// 3. Operator and Viewer accounts
	opClaims, _, err := provider.Authenticate(ctx, "operator@grove.io", "grove1234!")
	if err != nil || opClaims.Role != RoleOperator {
		t.Errorf("operator auth failed: %v, claims: %+v", err, opClaims)
	}

	vwClaims, _, err := provider.Authenticate(ctx, "viewer@grove.io", "grove1234!")
	if err != nil || vwClaims.Role != RoleViewer {
		t.Errorf("viewer auth failed: %v, claims: %+v", err, vwClaims)
	}

	// 4. Dynamic user registration with client hash
	newClientHash := ComputeClientHash("custom@grove.io", "mysecret99!")
	provider.RegisterUserWithClientHash("usr_custom", "custom@grove.io", RoleOperator, newClientHash)

	custClaims, _, err := provider.Authenticate(ctx, "custom@grove.io", newClientHash)
	if err != nil || custClaims.UserID != "usr_custom" {
		t.Errorf("custom user auth failed: %v", err)
	}

	// 5. Invalid credentials
	_, _, err = provider.Authenticate(ctx, "admin@grove.io", "wrongpassword")
	if err == nil {
		t.Errorf("expected error for wrong password, got nil")
	}

	_, _, err = provider.Authenticate(ctx, "nonexistent@grove.io", "grove1234!")
	if err == nil {
		t.Errorf("expected error for non-existent user, got nil")
	}
}

func TestPocketBaseAuthProvider_DemoFallback(t *testing.T) {
	secret := "test-secret-key-32-chars-long-abc"
	// Point to non-existent PB server so it falls back to demo accounts
	provider := NewPocketBaseAuthProvider("http://127.0.0.1:54321", secret)

	ctx := context.Background()

	// 1. Admin login success
	claims, token, err := provider.Authenticate(ctx, "admin@grove.io", "grove1234!")
	if err != nil {
		t.Fatalf("unexpected error for admin login: %v", err)
	}
	if claims.Role != RoleAdmin || claims.UserID != "usr_admin" {
		t.Errorf("unexpected claims: %+v", claims)
	}
	if token == "" {
		t.Errorf("expected non-empty token")
	}

	// Verify token validity
	parsed, err := ValidateToken(token, secret)
	if err != nil {
		t.Fatalf("failed to validate minted token: %v", err)
	}
	if parsed.Email != "admin@grove.io" || parsed.Role != RoleAdmin {
		t.Errorf("mismatched parsed claims: %+v", parsed)
	}

	// 2. Operator login success
	claims, _, err = provider.Authenticate(ctx, "operator@grove.io", "grove1234!")
	if err != nil {
		t.Fatalf("unexpected error for operator login: %v", err)
	}
	if claims.Role != RoleOperator {
		t.Errorf("expected operator role, got %s", claims.Role)
	}

	// 3. Viewer login success
	claims, _, err = provider.Authenticate(ctx, "viewer@grove.io", "grove1234!")
	if err != nil {
		t.Fatalf("unexpected error for viewer login: %v", err)
	}
	if claims.Role != RoleViewer {
		t.Errorf("expected viewer role, got %s", claims.Role)
	}

	// 4. Invalid password
	_, _, err = provider.Authenticate(ctx, "admin@grove.io", "wrongpassword")
	if err == nil {
		t.Errorf("expected error for wrong password, got nil")
	}

	// 5. Unknown user
	_, _, err = provider.Authenticate(ctx, "unknown@grove.io", "grove1234!")
	if err == nil {
		t.Errorf("expected error for unknown user, got nil")
	}
}

func TestPocketBaseAuthProvider_MockServer(t *testing.T) {
	secret := "test-secret-key-32-chars-long-abc"

	mockPB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/collections/users/auth-with-password" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{
				"token": "pb-jwt-dummy-token",
				"record": {
					"id": "rec_pb_123",
					"email": "pbuser@grove.io",
					"role": "operator"
				}
			}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer mockPB.Close()

	provider := NewPocketBaseAuthProvider(mockPB.URL, secret)
	// Check if loopback connection is allowed in sandbox
	_, dialErr := http.Get(mockPB.URL)
	if dialErr != nil && strings.Contains(dialErr.Error(), "operation not permitted") {
		t.Skipf("skipping mock PB test due to sandbox network restriction: %v", dialErr)
		return
	}

	claims, token, err := provider.Authenticate(context.Background(), "pbuser@grove.io", "password")
	if err != nil {
		if strings.Contains(err.Error(), "operation not permitted") {
			t.Skipf("skipping mock PB test due to sandbox network restriction: %v", err)
			return
		}
		t.Fatalf("unexpected error from mock pb: %v", err)
	}
	if claims.UserID != "rec_pb_123" || claims.Role != RoleOperator {
		t.Errorf("unexpected claims: %+v", claims)
	}
	if token == "" {
		t.Errorf("expected non-empty token")
	}
}

// --- Stage 3 Authentication Benchmarks ---

func BenchmarkInProcessLogin_PreHashed(b *testing.B) {
	jwtSecret := "test-jwt-secret-key-32-chars-long"
	serverSecret := "test-server-salt-key-999"
	provider := NewInProcessAuthProvider(jwtSecret, serverSecret)
	ctx := context.Background()
	clientHash := ComputeClientHash("admin@grove.io", "grove1234!")

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _, err := provider.Authenticate(ctx, "admin@grove.io", clientHash)
		if err != nil {
			b.Fatalf("unexpected error: %v", err)
		}
	}
}

func BenchmarkInProcessLogin_PreHashed_Parallel(b *testing.B) {
	jwtSecret := "test-jwt-secret-key-32-chars-long"
	serverSecret := "test-server-salt-key-999"
	provider := NewInProcessAuthProvider(jwtSecret, serverSecret)
	ctx := context.Background()
	clientHash := ComputeClientHash("admin@grove.io", "grove1234!")

	b.ResetTimer()
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, _, err := provider.Authenticate(ctx, "admin@grove.io", clientHash)
			if err != nil {
				b.Fatalf("unexpected error: %v", err)
			}
		}
	})
}

func BenchmarkInProcessLogin_PlainText(b *testing.B) {
	jwtSecret := "test-jwt-secret-key-32-chars-long"
	serverSecret := "test-server-salt-key-999"
	provider := NewInProcessAuthProvider(jwtSecret, serverSecret)
	ctx := context.Background()

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _, err := provider.Authenticate(ctx, "admin@grove.io", "grove1234!")
		if err != nil {
			b.Fatalf("unexpected error: %v", err)
		}
	}
}
