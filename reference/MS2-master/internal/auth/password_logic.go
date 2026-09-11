package auth

import (
	"context"
	"database/sql"
	"errors"
	db "ms2/infrastructure/postgres"
	authv1 "ms2/internal/gen/proto/auth/v1"
	"time"

	"ms2/pkg/events"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

func (s *LocalService) ForgotPassword(ctx context.Context, email string) error {
	// 1. Get User
	creds, err := s.queries.GetCredentialsByEmail(ctx, email)
	if err != nil {
		if err == sql.ErrNoRows {
			// Don't leak user existence? For MS2 we'll just return success to client but do nothing
			return nil
		}
		return err
	}

	// 2. Generate Reset Token
	rToken := s.generateSecureToken()
	err = s.queries.CreateUserToken(ctx, db.CreateUserTokenParams{
		ID:        uuid.New(),
		UserID:    creds.ID,
		TokenType: "reset",
		TokenHash: rToken,
		ExpiresAt: time.Now().Add(1 * time.Hour),
	})
	if err != nil {
		return err
	}

	// 3. Publish Event
	return s.events.Publish(ctx, events.TopicPasswordResetRequested, &authv1.PasswordResetRequested{
		UserId: creds.ID.String(),
		Email:  email,
		Token:  rToken,
	})
}

func (s *LocalService) ResetPassword(ctx context.Context, token, newPassword string) error {
	// 1. Validate Token
	t, err := s.queries.GetTokenByHash(ctx, token)
	if err != nil || t.TokenType != "reset" || time.Now().After(t.ExpiresAt) {
		return errors.New("invalid or expired reset token")
	}

	// 2. Hash New Password
	hp, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	// 3. Update DB (atomic if possible)
	err = s.queries.UpdatePassword(ctx, db.UpdatePasswordParams{
		UserID:       t.UserID,
		PasswordHash: string(hp),
	})
	if err != nil {
		return err
	}

	// 4. Cleanup token
	_ = s.queries.DeleteToken(ctx, t.ID)

	return nil
}

func (s *LocalService) ChangePassword(ctx context.Context, userID string, currentPwd, newPwd string) error {
	// 1. Get current credentials using sqlc
	uID, err := uuid.Parse(userID)
	if err != nil {
		return err
	}

	creds, err := s.queries.GetCredentialsByUserID(ctx, uID)
	if err != nil {
		return err
	}

	// 2. Verify current password
	if err := bcrypt.CompareHashAndPassword([]byte(creds.PasswordHash), []byte(currentPwd)); err != nil {
		return errors.New("current password does not match")
	}

	// 3. Hash new password
	newHash, err := bcrypt.GenerateFromPassword([]byte(newPwd), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	// 4. Update in DB
	return s.queries.UpdatePassword(ctx, db.UpdatePasswordParams{
		UserID:       uID,
		PasswordHash: string(newHash),
	})
}
