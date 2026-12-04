package db

import (
	"context"
	"time"
)

const (
	DefaultCompanyID = "comp_default"
	DefaultCurrency  = "KRW"
	DefaultActorID   = "system"
)

// ExecutionScope carries cross-cutting multi-company, currency, fiscal period,
// and actor metadata across repositories, posting engines, and audit sinks.
type ExecutionScope struct {
	CompanyID    string
	Currency     string
	FiscalPeriod string // YYYY-MM
	ActorID      string
}

type scopeContextKey struct{}

// WithScope attaches an ExecutionScope to ctx after normalizing empty fields to safe defaults.
func WithScope(ctx context.Context, scope ExecutionScope) context.Context {
	return context.WithValue(ctx, scopeContextKey{}, normalizeScope(scope))
}

// ScopeFromContext extracts the ExecutionScope from ctx, returning safe defaults when unset.
func ScopeFromContext(ctx context.Context) ExecutionScope {
	if ctx != nil {
		if scope, ok := ctx.Value(scopeContextKey{}).(ExecutionScope); ok {
			return normalizeScope(scope)
		}
	}
	return normalizeScope(ExecutionScope{})
}

func normalizeScope(s ExecutionScope) ExecutionScope {
	if s.CompanyID == "" {
		s.CompanyID = DefaultCompanyID
	}
	if s.Currency == "" {
		s.Currency = DefaultCurrency
	}
	if s.FiscalPeriod == "" {
		s.FiscalPeriod = time.Now().UTC().Format("2006-01")
	}
	if s.ActorID == "" {
		s.ActorID = DefaultActorID
	}
	return s
}
