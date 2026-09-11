package auth

import (
	"testing"
	"time"
)

func TestJWTGenerateAndValidate(t *testing.T) {
	secret := "test-secret-key-12345"
	userID := "usr_alice"
	email := "alice@grove.io"
	role := "admin"

	// 1. Generate Token
	tokenStr, err := GenerateToken(userID, email, role, secret, 1*time.Hour)
	if err != nil {
		t.Fatalf("failed to generate token: %v", err)
	}

	// 2. Validate Token
	claims, err := ValidateToken(tokenStr, secret)
	if err != nil {
		t.Fatalf("failed to validate valid token: %v", err)
	}

	if claims.UserID != userID || claims.Email != email || claims.Role != role {
		t.Errorf("claims mismatch: %+v", claims)
	}

	// 3. Reject Token with invalid secret
	_, err = ValidateToken(tokenStr, "wrong-secret")
	if err == nil {
		t.Error("expected error for invalid secret, got nil")
	}

	// 4. Reject Expired Token
	expiredToken, err := GenerateToken(userID, email, role, secret, -1*time.Second)
	if err != nil {
		t.Fatalf("failed to generate expired token: %v", err)
	}
	_, err = ValidateToken(expiredToken, secret)
	if err == nil {
		t.Error("expected error for expired token, got nil")
	}
}
