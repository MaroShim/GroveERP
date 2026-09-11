package bridge

import (
	"context"
	"net/http"

	"connectrpc.com/connect"

	profilev1 "ms2/gen/profile/v1"
	"ms2/gen/profile/v1/profilev1connect"
	"ms2/pkg/config"
)

// ProfileBridge Gateway 및 타 서비스에서 Profile 서비스에 접근하는 인터페이스
type ProfileBridge interface {
	GetProfile(ctx context.Context, req *profilev1.GetProfileRequest) (*profilev1.GetProfileResponse, error)
	UpdateProfile(ctx context.Context, req *profilev1.UpdateProfileRequest) (*profilev1.UpdateProfileResponse, error)
}

// In-Memory Direct Bridge (Monolith 모드용)
type localProfileBridge struct {
	handler profilev1connect.ProfileServiceHandler
}

func NewLocalProfileBridge(handler profilev1connect.ProfileServiceHandler) ProfileBridge {
	return &localProfileBridge{handler: handler}
}

func (b *localProfileBridge) GetProfile(ctx context.Context, req *profilev1.GetProfileRequest) (*profilev1.GetProfileResponse, error) {
	connectReq := connect.NewRequest(req)
	res, err := b.handler.GetProfile(ctx, connectReq)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *localProfileBridge) UpdateProfile(ctx context.Context, req *profilev1.UpdateProfileRequest) (*profilev1.UpdateProfileResponse, error) {
	connectReq := connect.NewRequest(req)
	res, err := b.handler.UpdateProfile(ctx, connectReq)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// Remote Connect-RPC Bridge (Microservice 모드용)
type remoteProfileBridge struct {
	client profilev1connect.ProfileServiceClient
}

func NewRemoteProfileBridge(httpClient connect.HTTPClient, baseURL string) ProfileBridge {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	client := profilev1connect.NewProfileServiceClient(httpClient, baseURL)
	return &remoteProfileBridge{client: client}
}

func (b *remoteProfileBridge) GetProfile(ctx context.Context, req *profilev1.GetProfileRequest) (*profilev1.GetProfileResponse, error) {
	res, err := b.client.GetProfile(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *remoteProfileBridge) UpdateProfile(ctx context.Context, req *profilev1.UpdateProfileRequest) (*profilev1.UpdateProfileResponse, error) {
	res, err := b.client.UpdateProfile(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// NewProfileBridge Config 모드에 따라 Local 또는 Remote Bridge 생성
func NewProfileBridge(
	cfg *config.Config,
	localHandler profilev1connect.ProfileServiceHandler,
	httpClient connect.HTTPClient,
) ProfileBridge {
	if cfg.App.Mode == config.RunModeMonolith && localHandler != nil {
		return NewLocalProfileBridge(localHandler)
	}
	return NewRemoteProfileBridge(httpClient, cfg.Services.ProfileURL)
}
