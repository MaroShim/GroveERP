package bridge

import (
	"ms2/internal/auth"
	"ms2/internal/email"
	"ms2/internal/exchange"
	"ms2/internal/lib/bootstrap"
	"ms2/internal/lib/types"
	"ms2/internal/payment"
	"ms2/internal/store"
	cache "ms2/pkg/cache"
	"net/http"
)

// Bridge handles service initialization and coordination.
type Bridge struct {
	cfg   *bootstrap.Config
	infra *bootstrap.InfraManager
	svcs  *types.ServiceSet
}

func New(cfg *bootstrap.Config) *Bridge {
	return &Bridge{
		cfg:   cfg,
		infra: bootstrap.NewInfraManager(cfg),
	}
}

func (b *Bridge) Close() {
	if b.infra != nil {
		b.infra.Close()
	}
}

func (b *Bridge) GetCache() *cache.Cache {
	return b.infra.GetCache()
}

func (b *Bridge) Services() *types.ServiceSet {
	if b.svcs == nil {
		// Default to empty init if accessed without explicit init (safety)
		b.svcs = b.Init(make(map[string]bool))
	}
	return b.svcs
}

// Service name constants
const (
	SvcGateway  = "gateway"
	SvcAuth     = "auth"
	SvcPayment  = "payment"
	SvcExchange = "exchange"
	SvcStore    = "store"
	SvcEmail    = "email"
)

// AllServices returns the list of all available services.
var AllServices = []string{SvcGateway, SvcAuth, SvcPayment, SvcExchange, SvcStore, SvcEmail}

// Init initializes services. If a service is in localServices, it's started in "local" mode, otherwise "remote".
func (b *Bridge) Init(localServices map[string]bool) *types.ServiceSet {
	db := b.infra.GetDB()
	cache := b.infra.GetCache().GetInternalClient()
	bus := b.infra.GetBus()

	cfg := b.cfg.Load()
	isLocal := func(name string) bool {
		// Strategic Decision: Always co-locate Auth with Gateway to minimize latency.
		if name == SvcAuth && localServices[SvcGateway] {
			return true
		}
		return localServices[name]
	}

	paySvc := payment.NewService(isLocal(SvcPayment), b.cfg, db, cache, bus)

	b.svcs = &types.ServiceSet{
		Auth:     auth.NewService(isLocal(SvcAuth), b.cfg, db, cache, bus),
		Payment:  paySvc,
		Exchange: exchange.NewService(isLocal(SvcExchange), b.cfg, db, paySvc),
		Store:    store.NewService(isLocal(SvcStore), b.cfg, db, paySvc, cache),
	}

	// Email worker is only started if explicitly selected
	if localServices[SvcEmail] {
		b.svcs.Email = email.NewService(bus, cfg)
	}

	return b.svcs
}

// GetHandlers returns a multiplexed handler for all Connect RPC services.
func (b *Bridge) GetHandlers() http.Handler {
	mux := http.NewServeMux()
	s := b.Services()

	if s.Auth != nil {
		mux.Handle(auth.NewHandler(s.Auth))
	}
	if s.Payment != nil {
		mux.Handle(payment.NewHandler(s.Payment))
	}
	if s.Exchange != nil {
		mux.Handle(exchange.NewHandler(s.Exchange))
	}
	if s.Store != nil {
		mux.Handle(store.NewHandler(s.Store))
	}

	return mux
}
