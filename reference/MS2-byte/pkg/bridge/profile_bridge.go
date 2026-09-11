package bridge

import (
	"context"
	"fmt"

	profilev1 "ms2/kitex_gen/profile/v1"
	"ms2/kitex_gen/profile/v1/profileservice"
	"ms2/pkg/config"
	"ms2/pkg/transport"
)

// ProfileBridge Gateway 및 타 서비스에서 Profile 서비스에 접근하는 인터페이스
type ProfileBridge interface {
	GetProfile(ctx context.Context, req *profilev1.GetProfileRequest) (*profilev1.GetProfileResponse, error)
	UpdateProfile(ctx context.Context, req *profilev1.UpdateProfileRequest) (*profilev1.UpdateProfileResponse, error)
}

// In-Memory Direct Bridge (Monolith 모드용)
type localProfileBridge struct {
	service profilev1.ProfileService
}

func NewLocalProfileBridge(service profilev1.ProfileService) ProfileBridge {
	return &localProfileBridge{service: service}
}

func (b *localProfileBridge) GetProfile(ctx context.Context, req *profilev1.GetProfileRequest) (*profilev1.GetProfileResponse, error) {
	return b.service.GetProfile(ctx, req)
}

func (b *localProfileBridge) UpdateProfile(ctx context.Context, req *profilev1.UpdateProfileRequest) (*profilev1.UpdateProfileResponse, error) {
	return b.service.UpdateProfile(ctx, req)
}

// Remote Kitex RPC Bridge (Microservice 모드용 - shmipc/UDS 지원)
type remoteProfileBridge struct {
	client profileservice.Client
}

func NewRemoteProfileBridge(targetAddr string) (ProfileBridge, error) {
	cliOpt := transport.GetClientOption("profile-service", targetAddr)
	cli, err := profileservice.NewClient("profile-service", cliOpt)
	if err != nil {
		return nil, fmt.Errorf("failed to create kitex profile client: %w", err)
	}
	return &remoteProfileBridge{client: cli}, nil
}

func (b *remoteProfileBridge) GetProfile(ctx context.Context, req *profilev1.GetProfileRequest) (*profilev1.GetProfileResponse, error) {
	return b.client.GetProfile(ctx, req)
}

func (b *remoteProfileBridge) UpdateProfile(ctx context.Context, req *profilev1.UpdateProfileRequest) (*profilev1.UpdateProfileResponse, error) {
	return b.client.UpdateProfile(ctx, req)
}

// NewProfileBridge Config 모드에 따라 Local 또는 Remote Bridge 생성
func NewProfileBridge(
	cfg *config.Config,
	localService profilev1.ProfileService,
) (ProfileBridge, error) {
	if cfg.App.Mode == config.RunModeMonolith && localService != nil {
		return NewLocalProfileBridge(localService), nil
	}
	return NewRemoteProfileBridge(cfg.Services.ProfileURL)
}
