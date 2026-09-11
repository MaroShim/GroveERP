package types

import (
	"ms2/internal/auth"
	"ms2/internal/email"
	"ms2/internal/exchange"
	"ms2/internal/payment"
	"ms2/internal/store"
)

// ServiceSet groups all business services used across the application.
type ServiceSet struct {
	Auth     auth.Service
	Payment  payment.Service
	Exchange exchange.Service
	Store    store.Service
	Email    *email.EmailService
}
