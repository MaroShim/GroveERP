package auth

import (
	"context"
	"database/sql"
	db "ms2/infrastructure/postgres"
	authv1 "ms2/internal/gen/proto/auth/v1"
	"ms2/pkg/events"

	"github.com/redis/rueidis"
)

type Service interface {
	Register(ctx context.Context, email, password, name string) (string, string, error)
	VerifyEmail(ctx context.Context, token string) error
	ForgotPassword(ctx context.Context, email string) error
	ResetPassword(ctx context.Context, token, newPassword string) error
	Logout(ctx context.Context, token string) error
	ChangePassword(ctx context.Context, userID string, currentPwd, newPwd string) error
	Login(ctx context.Context, email, password string) (string, string, error)
	Validate(ctx context.Context, tokenStr string) (string, string, string, string, bool, error)
	GetProfile(ctx context.Context, id string) (*authv1.Profile, error)
	UpdateProfile(ctx context.Context, profile *authv1.Profile) error
}

type LocalService struct {
	db        *sql.DB
	queries   *db.Queries
	cache     rueidis.Client
	events    events.EventBus
	secretKey []byte
}

func NewLocalService(dbConn *sql.DB, cache rueidis.Client, eb events.EventBus, secret string) *LocalService {
	if secret == "" {
		secret = "ms2-default-secret-key-change-it-in-prod"
	}
	return &LocalService{
		db:        dbConn,
		queries:   db.New(dbConn),
		cache:     cache,
		events:    eb,
		secretKey: []byte(secret),
	}
}
