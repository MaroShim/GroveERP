package auth

import (
	"database/sql"
	"ms2/internal/lib/bootstrap"

	"ms2/pkg/events"

	"github.com/redis/rueidis"
)

// NewService returns an Auth Service (Local or Remote) based on the mode.
func NewService(isLocal bool, cfg *bootstrap.Config, db *sql.DB, cache rueidis.Client, eb events.EventBus) Service {
	if isLocal {
		secret := cfg.Get("AUTH_SECRET", "")
		return NewLocalService(db, cache, eb, secret)
	}

	authAddr := cfg.Get("AUTH_ADDR", "http://localhost:50051")
	return NewRemoteService(authAddr)
}
