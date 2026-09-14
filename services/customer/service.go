package customer

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	customerv1 "grove/kitex_gen/customer/v1"
)

// Service implements CustomerService for Kitex and standard gRPC.
type Service struct {
	customerv1.UnimplementedCustomerServiceServer
	mu    sync.RWMutex
	items map[string]*customerv1.Customer
}

// NewService creates a new Customer domain service instance.
func NewService() *Service {
	return &Service{
		items: make(map[string]*customerv1.Customer),
	}
}

func (s *Service) GetCustomer(ctx context.Context, req *customerv1.GetCustomerRequest) (*customerv1.GetCustomerResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("id is required")
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	item, exists := s.items[req.Id]
	if !exists {
		return nil, fmt.Errorf("customer with id %s not found", req.Id)
	}

	return &customerv1.GetCustomerResponse{
		Item: item,
	}, nil
}

func (s *Service) CreateCustomer(ctx context.Context, req *customerv1.CreateCustomerRequest) (*customerv1.CreateCustomerResponse, error) {
	if req == nil || req.Name == "" {
		return nil, errors.New("name is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC().Format(time.RFC3339)
	id := fmt.Sprintf("customer_%d", time.Now().UnixNano())

	item := &customerv1.Customer{
		Id:        id,
		Name:      req.Name,
		Status:    "ACTIVE",
		CreatedAt: now,
		UpdatedAt: now,
	}

	s.items[id] = item

	return &customerv1.CreateCustomerResponse{
		Item: item,
	}, nil
}

func (s *Service) ListCustomers(ctx context.Context, req *customerv1.ListCustomersRequest) (*customerv1.ListCustomersResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	items := make([]*customerv1.Customer, 0, len(s.items))
	for _, it := range s.items {
		items = append(items, it)
	}

	return &customerv1.ListCustomersResponse{
		Items: items,
		Total: int64(len(items)),
	}, nil
}
