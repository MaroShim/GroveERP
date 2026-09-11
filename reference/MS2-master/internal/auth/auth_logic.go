package auth

import (
	"context"
	"database/sql"
	"errors"
	"ms2/infrastructure/observability"
	db "ms2/infrastructure/postgres"
	authv1 "ms2/internal/gen/proto/auth/v1"
	"time"

	"ms2/pkg/events"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

func (s *LocalService) Register(ctx context.Context, email, password, name string) (string, string, error) {
	// 1. Hash Password
	hp, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", "", err
	}

	// 2. Transcations for User + Credentials
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback()

	qtx := s.queries.WithTx(tx)

	userID := uuid.New()

	// 3. Create User
	_, err = qtx.CreateUser(ctx, db.CreateUserParams{
		ID:    userID,
		Email: email,
		Name:  name,
	})
	if err != nil {
		return "", "", err
	}

	// 4. Create Credentials
	err = qtx.CreateUserCredentials(ctx, db.CreateUserCredentialsParams{
		UserID:       userID,
		PasswordHash: string(hp),
	})
	if err != nil {
		return "", "", err
	}

	if err := tx.Commit(); err != nil {
		return "", "", err
	}

	// 5. Issue Real JWT
	role := "user" // Default for registration
	token, err := s.generateJWT(userID.String(), role)
	if err != nil {
		return "", "", err
	}

	// Cache the validation result (value is "userID:role:name:email")
	tokenVal := userID.String() + ":" + role + ":" + name + ":" + email
	_ = s.cache.Do(ctx, s.cache.B().Set().Key("auth:token:"+token).Value(tokenVal).Ex(24*time.Hour).Build())

	// 6. Generate Verification Token
	vToken := s.generateSecureToken()
	err = s.queries.CreateUserToken(ctx, db.CreateUserTokenParams{
		ID:        uuid.New(),
		UserID:    userID,
		TokenType: "verification",
		TokenHash: vToken, // Using raw token for simplicity in this demo, in prod use hash
		ExpiresAt: time.Now().Add(48 * time.Hour),
	})
	if err != nil {
		// Non-blocking but log it
		observability.Error().Err(err).Msg("Failed to create verification token")
	}

	// 7. Publish events
	_ = s.events.Publish(ctx, events.TopicUserRegistered, &authv1.UserRegistered{
		UserId: userID.String(),
		Email:  email,
		Name:   name,
	})

	_ = s.events.Publish(ctx, events.TopicEmailVerificationRequired, &authv1.EmailVerificationRequired{
		UserId: userID.String(),
		Email:  email,
		Token:  vToken,
	})

	return userID.String(), token, nil
}

func (s *LocalService) Login(ctx context.Context, email, password string) (string, string, error) {
	// 1. Brute-force Protection: Check failed attempts
	attemptKey := "login_attempts:" + email
	resp := s.cache.Do(ctx, s.cache.B().Get().Key(attemptKey).Build())
	if err := resp.Error(); err == nil {
		attempts, _ := resp.AsInt64()
		if attempts >= 5 {
			return "", "", errors.New("too many failed login attempts, please try again later (15m)")
		}
	}

	// 2. Get credentials
	creds, err := s.queries.GetCredentialsByEmail(ctx, email)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", "", errors.New("invalid email or password")
		}
		return "", "", err
	}

	// 3. Check Password
	if err := bcrypt.CompareHashAndPassword([]byte(creds.PasswordHash), []byte(password)); err != nil {
		// Increment failed attempts on failure
		_ = s.cache.Do(ctx, s.cache.B().Incr().Key(attemptKey).Build())
		_ = s.cache.Do(ctx, s.cache.B().Expire().Key(attemptKey).Seconds(15*60).Build())
		return "", "", errors.New("invalid email or password")
	}

	// 4. Success: Reset failed attempts
	_ = s.cache.Do(ctx, s.cache.B().Del().Key(attemptKey).Build())

	// 5. Issue Real JWT
	token, err := s.generateJWT(creds.ID.String(), creds.Role)
	if err != nil {
		return "", "", err
	}

	// 6. Cache the validation result (value is "userID:role:name:email")
	tokenVal := creds.ID.String() + ":" + creds.Role + ":" + creds.Name + ":" + creds.Email
	_ = s.cache.Do(ctx, s.cache.B().Set().Key("auth:token:"+token).Value(tokenVal).Ex(24*time.Hour).Build())

	return creds.ID.String(), token, nil
}

func (s *LocalService) Validate(ctx context.Context, tokenStr string) (string, string, string, string, bool, error) {
	// 1. Check Cache First (High Performance & Blacklist Check)
	resp := s.cache.Do(ctx, s.cache.B().Get().Key("auth:token:"+tokenStr).Build())
	if err := resp.Error(); err == nil {
		val, _ := resp.ToString()
		if val == "BLACKLISTED" {
			return "", "", "", "", false, errors.New("token is revoked")
		}

		// val = "userID:role:name:email"
		parts := strings.Split(val, ":")
		if len(parts) >= 4 {
			return parts[0], parts[1], parts[2], parts[3], true, nil
		}
		if len(parts) >= 2 {
			return parts[0], parts[1], "", "", true, nil
		}
	}

	// 2. Cache Miss: Parse and Verify JWT
	token, err := jwt.Parse(tokenStr, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return s.secretKey, nil
	})

	if err != nil || !token.Valid {
		return "", "", "", "", false, nil
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return "", "", "", "", false, nil
	}

	userID, _ := claims["sub"].(string)
	role, _ := claims["role"].(string)

	if userID == "" || role == "" {
		return "", "", "", "", false, nil
	}

	// 3. Re-fetch user details for cache (placeholder logic)
	tokenVal := userID + ":" + role + "::"
	_ = s.cache.Do(ctx, s.cache.B().Set().Key("auth:token:"+tokenStr).Value(tokenVal).Ex(1*time.Hour).Build())

	return userID, role, "", "", true, nil
}

func (s *LocalService) Logout(ctx context.Context, token string) error {
	// Revocation: Blacklist the token by setting a flag with expiration
	// We use the same max expiration (24h) to be safe.
	return s.cache.Do(ctx, s.cache.B().Set().Key("auth:token:"+token).Value("BLACKLISTED").Ex(24*time.Hour).Build()).Error()
}

func (s *LocalService) VerifyEmail(ctx context.Context, token string) error {
	t, err := s.queries.GetTokenByHash(ctx, token)
	if err != nil {
		if err == sql.ErrNoRows {
			return errors.New("invalid or expired token")
		}
		return err
	}

	if t.TokenType != "verification" || time.Now().After(t.ExpiresAt) {
		return errors.New("invalid or expired token")
	}

	// Update User
	err = s.queries.SetUserVerified(ctx, db.SetUserVerifiedParams{
		ID:         t.UserID,
		IsVerified: true,
	})
	if err != nil {
		return err
	}

	// Delete used token
	_ = s.queries.DeleteToken(ctx, t.ID)

	return nil
}
