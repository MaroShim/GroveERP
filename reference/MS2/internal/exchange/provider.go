package exchange

import (
	"database/sql"
	"ms2/internal/lib/bootstrap"
	"ms2/internal/payment"
)

// NewService creates a service based on the specified mode.
func NewService(isLocal bool, cfg *bootstrap.Config, db *sql.DB, paySvc payment.Service) Service {
	if isLocal {
		return NewLocalService(db, paySvc)
	}
	return NewRemoteService(cfg.Get("EXCHANGE_SERVICE_ADDR", "localhost:50053"))
}
