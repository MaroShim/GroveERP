package store

import (
	"database/sql"
	"ms2/internal/lib/bootstrap"
	"ms2/internal/payment"

	"github.com/redis/rueidis"
)

// NewService creates a service based on the specified mode.
func NewService(isLocal bool, cfg *bootstrap.Config, dbConn *sql.DB, paymentSvc payment.Service, cache rueidis.Client) Service {
	if isLocal {
		return NewLocalService(dbConn, paymentSvc, cache)
	}
	return NewRemoteService(cfg.Get("STORE_SERVICE_ADDR", "localhost:50054"))
}
