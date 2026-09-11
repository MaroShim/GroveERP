package payment

import (
	"database/sql"
	"ms2/internal/lib/bootstrap"
	"ms2/pkg/events"

	"github.com/redis/rueidis"
)

// NewService creates a service based on the specified mode.
func NewService(isLocal bool, cfg *bootstrap.Config, db *sql.DB, client rueidis.Client, bus events.EventBus) Service {
	if isLocal {
		return NewLocalService(db, client, bus)
	}
	return NewRemoteService(cfg.Get("PAYMENT_SERVICE_ADDR", "localhost:50052"))
}
