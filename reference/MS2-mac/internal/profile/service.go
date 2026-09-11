package profile

import (
	"context"
	"fmt"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	profilev1 "ms2/gen/profile/v1"
	"ms2/gen/profile/v1/profilev1connect"
	"ms2/internal/profile/db"
	"ms2/pkg/cache"
)

// Service Profile 서비스 구조체
type Service struct {
	queries *db.Queries
	cache   cache.Cache
}

// NewService Profile 서비스 생성
func NewService(queries *db.Queries, cache cache.Cache) *Service {
	return &Service{
		queries: queries,
		cache:   cache,
	}
}

// Ensure interface implementation
var _ profilev1connect.ProfileServiceHandler = (*Service)(nil)

// GetProfile 유저 프로필 조회 (L1/L2 캐시 우선 조회)
func (s *Service) GetProfile(
	ctx context.Context,
	req *connect.Request[profilev1.GetProfileRequest],
) (*connect.Response[profilev1.GetProfileResponse], error) {
	userID := req.Msg.UserId
	if userID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("user_id is required"))
	}

	cacheKey := fmt.Sprintf("profile:%s", userID)
	if s.cache != nil {
		var cachedProfile profilev1.Profile
		found, err := s.cache.Get(ctx, cacheKey, &cachedProfile)
		if err == nil && found {
			return connect.NewResponse(&profilev1.GetProfileResponse{Profile: &cachedProfile}), nil
		}
	}

	p, err := s.queries.GetProfileByUserID(ctx, userID)
	if err != nil {
		if err == pgx.ErrNoRows {
			// 기본 프로필 반환
			return connect.NewResponse(&profilev1.GetProfileResponse{
				Profile: &profilev1.Profile{
					UserId:   userID,
					Nickname: "User",
				},
			}), nil
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get profile: %w", err))
	}

	respProfile := &profilev1.Profile{
		UserId:    p.UserID,
		Nickname:  p.Nickname,
		Bio:       p.Bio,
		AvatarUrl: p.AvatarUrl,
		CreatedAt: p.CreatedAt.Time.Format(time.RFC3339),
		UpdatedAt: p.UpdatedAt.Time.Format(time.RFC3339),
	}

	if s.cache != nil {
		_ = s.cache.Set(ctx, cacheKey, respProfile, 10*time.Minute)
	}

	return connect.NewResponse(&profilev1.GetProfileResponse{Profile: respProfile}), nil
}

// UpdateProfile 유저 프로필 수정 (DB Upsert 후 캐시 갱신/무효화)
func (s *Service) UpdateProfile(
	ctx context.Context,
	req *connect.Request[profilev1.UpdateProfileRequest],
) (*connect.Response[profilev1.UpdateProfileResponse], error) {
	msg := req.Msg
	if msg.UserId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("user_id is required"))
	}

	p, err := s.queries.UpsertProfile(ctx, db.UpsertProfileParams{
		UserID:    msg.UserId,
		Nickname:  msg.Nickname,
		Bio:       msg.Bio,
		AvatarUrl: msg.AvatarUrl,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to update profile: %w", err))
	}

	respProfile := &profilev1.Profile{
		UserId:    p.UserID,
		Nickname:  p.Nickname,
		Bio:       p.Bio,
		AvatarUrl: p.AvatarUrl,
		UpdatedAt: p.UpdatedAt.Time.Format(time.RFC3339),
	}

	if s.cache != nil {
		cacheKey := fmt.Sprintf("profile:%s", msg.UserId)
		_ = s.cache.Set(ctx, cacheKey, respProfile, 10*time.Minute)
	}

	return connect.NewResponse(&profilev1.UpdateProfileResponse{Profile: respProfile}), nil
}
