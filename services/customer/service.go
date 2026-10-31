package customer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bytedance/sonic"

	"grove/internal/cache"
	"grove/internal/db"
	"grove/internal/id"
	customerv1 "grove/kitex_gen/customer/v1"
)

const (
	customerCachePrefix = "customer:item:"
	customerCacheTTL    = 10 * time.Minute
)

// Option configures Service with optional dependencies.
type Option func(*Service)

// WithCache injects L1 Client-Side Caching (Rueidis) into CustomerService.
func WithCache(c cache.Cache) Option {
	return func(s *Service) {
		s.cache = c
	}
}

// Service implements CustomerService for Kitex RPC and monolith dispatch.
type Service struct {
	customerv1.UnimplementedCustomerServiceServer
	repo  db.CustomerRepository
	cache cache.Cache
}

// NewService creates a new Customer domain service instance backed by db.CustomerRepository.
func NewService(repo db.CustomerRepository, opts ...Option) *Service {
	s := &Service{
		repo: repo,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *Service) GetCustomer(ctx context.Context, req *customerv1.GetCustomerRequest) (*customerv1.GetCustomerResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("customer id is required")
	}

	// 1. Try L1 CSC Cache lookup with Singleflight suppression
	if s.cache != nil {
		cacheKey := customerCachePrefix + req.Id
		var protoCust customerv1.Customer
		err := s.cache.GetOrCompute(ctx, cacheKey, &protoCust, customerCacheTTL, func(c context.Context) (any, error) {
			cust, err := s.repo.Get(c, req.Id)
			if err != nil {
				return nil, err
			}
			return toProtoCustomer(cust), nil
		})
		if err == nil {
			return &customerv1.GetCustomerResponse{
				Item: &protoCust,
			}, nil
		}
	}

	// 2. Direct Repository lookup
	cust, err := s.repo.Get(ctx, req.Id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, fmt.Errorf("customer with id %s not found: %w", req.Id, db.ErrNotFound)
		}
		return nil, err
	}

	return &customerv1.GetCustomerResponse{
		Item: toProtoCustomer(cust),
	}, nil
}

func (s *Service) CreateCustomer(ctx context.Context, req *customerv1.CreateCustomerRequest) (*customerv1.CreateCustomerResponse, error) {
	if req == nil || req.Name == "" {
		return nil, errors.New("customer name is required")
	}
	if req.TaxId == "" {
		return nil, errors.New("tax_id is required")
	}

	tier := req.Tier
	if tier == "" {
		tier = "STANDARD"
	}
	paymentTerms := req.PaymentTerms
	if paymentTerms == "" {
		paymentTerms = "NET30"
	}
	createdBy := req.CreatedBy
	if createdBy == "" {
		createdBy = "system"
	}

	cust := &db.Customer{
		ID:                 id.NewWithPrefix("cust_"),
		Name:               req.Name,
		TaxID:              req.TaxId,
		Tier:               tier,
		Status:             "ACTIVE",
		CreditLimit:        req.CreditLimit,
		OutstandingBalance: 0,
		PaymentTerms:       paymentTerms,
		ContactEmail:       req.ContactEmail,
		ContactPhone:       req.ContactPhone,
		CreatedBy:          createdBy,
		UpdatedBy:          createdBy,
	}

	if err := s.repo.Create(ctx, cust); err != nil {
		return nil, err
	}

	// Update cache
	if s.cache != nil {
		if b, err := sonic.Marshal(cust); err == nil {
			_ = s.cache.Set(ctx, customerCachePrefix+cust.ID, b, customerCacheTTL)
		}
	}

	return &customerv1.CreateCustomerResponse{
		Item: toProtoCustomer(cust),
	}, nil
}

func (s *Service) UpdateCustomer(ctx context.Context, req *customerv1.UpdateCustomerRequest) (*customerv1.UpdateCustomerResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("customer id is required")
	}

	cust := &db.Customer{
		ID:           req.Id,
		Name:         req.Name,
		TaxID:        req.TaxId,
		Tier:         req.Tier,
		Status:       req.Status,
		CreditLimit:  req.CreditLimit,
		PaymentTerms: req.PaymentTerms,
		ContactEmail: req.ContactEmail,
		ContactPhone: req.ContactPhone,
		UpdatedBy:    req.UpdatedBy,
	}

	if err := s.repo.Update(ctx, cust); err != nil {
		return nil, err
	}

	// Invalidate and update cache
	if s.cache != nil {
		cacheKey := customerCachePrefix + cust.ID
		_ = s.cache.Delete(ctx, cacheKey)
		if b, err := sonic.Marshal(cust); err == nil {
			_ = s.cache.Set(ctx, cacheKey, b, customerCacheTTL)
		}
	}

	return &customerv1.UpdateCustomerResponse{
		Item: toProtoCustomer(cust),
	}, nil
}

func (s *Service) ListCustomers(ctx context.Context, req *customerv1.ListCustomersRequest) (*customerv1.ListCustomersResponse, error) {
	limit := int32(50)
	offset := int32(0)
	if req != nil {
		if req.Limit > 0 {
			limit = req.Limit
		}
		if req.Offset >= 0 {
			offset = req.Offset
		}
	}

	customers, err := s.repo.List(ctx, limit, offset)
	if err != nil {
		return nil, err
	}

	items := make([]*customerv1.Customer, len(customers))
	for i, c := range customers {
		items[i] = toProtoCustomer(c)
	}

	return &customerv1.ListCustomersResponse{
		Items: items,
		Total: int64(len(items)),
	}, nil
}

// CheckCreditLimit verifies whether an order amount can be granted under the customer's credit limit.
func (s *Service) CheckCreditLimit(ctx context.Context, req *customerv1.CheckCreditLimitRequest) (*customerv1.CheckCreditLimitResponse, error) {
	if req == nil || req.CustomerId == "" {
		return nil, errors.New("customer_id is required")
	}

	getResp, err := s.GetCustomer(ctx, &customerv1.GetCustomerRequest{Id: req.CustomerId})
	if err != nil {
		return nil, err
	}
	cust := getResp.Item

	if cust.Status != "ACTIVE" {
		return &customerv1.CheckCreditLimitResponse{
			Allowed:          false,
			CreditLimit:      cust.CreditLimit,
			CurrentBalance:   cust.OutstandingBalance,
			ProjectedBalance: cust.OutstandingBalance + req.OrderAmount,
			Reason:           fmt.Sprintf("customer account status is %s", cust.Status),
		}, nil
	}

	projected := cust.OutstandingBalance + req.OrderAmount
	if cust.CreditLimit > 0 && projected > cust.CreditLimit {
		return &customerv1.CheckCreditLimitResponse{
			Allowed:          false,
			CreditLimit:      cust.CreditLimit,
			CurrentBalance:   cust.OutstandingBalance,
			ProjectedBalance: projected,
			Reason: fmt.Sprintf("credit limit exceeded: current %d + order %d = %d exceeds limit %d",
				cust.OutstandingBalance, req.OrderAmount, projected, cust.CreditLimit),
		}, nil
	}

	return &customerv1.CheckCreditLimitResponse{
		Allowed:          true,
		CreditLimit:      cust.CreditLimit,
		CurrentBalance:   cust.OutstandingBalance,
		ProjectedBalance: projected,
		Reason:           "approved",
	}, nil
}

// AdjustBalance atomically alters the outstanding balance when invoices are issued or paid.
func (s *Service) AdjustBalance(ctx context.Context, req *customerv1.AdjustBalanceRequest) (*customerv1.AdjustBalanceResponse, error) {
	if req == nil || req.CustomerId == "" {
		return nil, errors.New("customer_id is required")
	}

	updatedBy := req.UpdatedBy
	if updatedBy == "" {
		updatedBy = "system"
	}

	prev, err := s.repo.Get(ctx, req.CustomerId)
	if err != nil {
		return nil, err
	}
	prevBal := prev.OutstandingBalance

	updated, err := s.repo.AdjustBalance(ctx, req.CustomerId, req.DeltaAmount, updatedBy)
	if err != nil {
		return nil, err
	}

	// Invalidate L1 Cache immediately
	if s.cache != nil {
		_ = s.cache.Delete(ctx, customerCachePrefix+req.CustomerId)
	}

	return &customerv1.AdjustBalanceResponse{
		Item:            toProtoCustomer(updated),
		PreviousBalance: prevBal,
		NewBalance:      updated.OutstandingBalance,
	}, nil
}

func toProtoCustomer(c *db.Customer) *customerv1.Customer {
	if c == nil {
		return nil
	}
	return &customerv1.Customer{
		Id:                 c.ID,
		Name:               c.Name,
		TaxId:              c.TaxID,
		Tier:               c.Tier,
		Status:             c.Status,
		CreditLimit:        c.CreditLimit,
		OutstandingBalance: c.OutstandingBalance,
		PaymentTerms:       c.PaymentTerms,
		ContactEmail:       c.ContactEmail,
		ContactPhone:       c.ContactPhone,
		CreatedAt:          c.CreatedAt.Format(time.RFC3339),
		CreatedBy:          c.CreatedBy,
		UpdatedAt:          c.UpdatedAt.Format(time.RFC3339),
		UpdatedBy:          c.UpdatedBy,
	}
}
