package auth

import (
	"context"
	"database/sql"
	db "ms2/infrastructure/postgres"
	authv1 "ms2/internal/gen/proto/auth/v1"
	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
)

// GetProfile implements profile retrieval (merged from Profile service)
func (s *LocalService) GetProfile(ctx context.Context, id string) (*authv1.Profile, error) {
	cacheKey := "profile:v1:" + id

	// 1. Try L1/L2 Cache with rueidis CSC
	resp := s.cache.DoCache(ctx, s.cache.B().Get().Key(cacheKey).Cache(), time.Minute)
	if err := resp.Error(); err == nil {
		var p authv1.Profile
		val, _ := resp.ToString()
		if err := sonic.UnmarshalString(val, &p); err == nil {
			return &p, nil
		}
	}

	// 2. Cache Miss: Query Database using sqlc
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}

	u, err := s.queries.GetUser(ctx, uid)
	if err != nil {
		if err == sql.ErrNoRows {
			// Seed if not exists (Compatibility with old Profile logic)
			u, err = s.queries.CreateUser(ctx, db.CreateUserParams{
				ID:    uid,
				Email: id + "@example.com",
				Name:  "User " + id,
			})
			if err != nil {
				return nil, err
			}
		} else {
			return nil, err
		}
	}

	p := &authv1.Profile{
		Id:    u.ID.String(),
		Email: u.Email,
		Name:  u.Name,
	}

	// 3. Update Cache (Async)
	go func() {
		val, _ := sonic.MarshalString(p)
		_ = s.cache.Do(context.Background(), s.cache.B().Set().Key(cacheKey).Value(val).Ex(time.Hour).Build())
	}()

	return p, nil
}

// UpdateProfile implements profile update (merged from Profile service)
func (s *LocalService) UpdateProfile(ctx context.Context, profile *authv1.Profile) error {
	uid, err := uuid.Parse(profile.Id)
	if err != nil {
		return err
	}

	// Update in DB
	err = s.queries.UpdateUser(ctx, db.UpdateUserParams{
		ID:    uid,
		Name:  profile.Name,
		Email: profile.Email,
	})
	if err != nil {
		return err
	}

	// Invalidate Cache
	cacheKey := "profile:v1:" + profile.Id
	_ = s.cache.Do(ctx, s.cache.B().Del().Key(cacheKey).Build())

	return nil
}
