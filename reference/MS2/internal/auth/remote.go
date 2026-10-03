package auth

import (
	"context"
	authv1 "ms2/internal/gen/proto/auth/v1"
	"ms2/internal/gen/proto/auth/v1/authv1connect"
	"net/http"

	"connectrpc.com/connect"
)

type RemoteService struct {
	client authv1connect.AuthServiceClient
}

func NewRemoteService(addr string) *RemoteService {
	return &RemoteService{
		client: authv1connect.NewAuthServiceClient(http.DefaultClient, addr),
	}
}

func (s *RemoteService) Register(ctx context.Context, email, password, name string) (string, string, error) {
	resp, err := s.client.Register(ctx, connect.NewRequest(&authv1.RegisterRequest{
		Email:    email,
		Password: password,
		Name:     name,
	}))
	if err != nil {
		return "", "", err
	}
	return resp.Msg.UserId, resp.Msg.Token, nil
}

func (s *RemoteService) VerifyEmail(ctx context.Context, token string) error {
	_, err := s.client.VerifyEmail(ctx, connect.NewRequest(&authv1.VerifyEmailRequest{Token: token}))
	return err
}

func (s *RemoteService) ForgotPassword(ctx context.Context, email string) error {
	_, err := s.client.ForgotPassword(ctx, connect.NewRequest(&authv1.ForgotPasswordRequest{Email: email}))
	return err
}

func (s *RemoteService) ResetPassword(ctx context.Context, token, newPassword string) error {
	_, err := s.client.ResetPassword(ctx, connect.NewRequest(&authv1.ResetPasswordRequest{
		Token:       token,
		NewPassword: newPassword,
	}))
	return err
}

func (s *RemoteService) Logout(ctx context.Context, token string) error {
	_, err := s.client.Logout(ctx, connect.NewRequest(&authv1.LogoutRequest{Token: token}))
	return err
}

func (s *RemoteService) ChangePassword(ctx context.Context, userID string, currentPwd, newPwd string) error {
	_, err := s.client.ChangePassword(ctx, connect.NewRequest(&authv1.ChangePasswordRequest{
		UserId:          userID,
		CurrentPassword: currentPwd,
		NewPassword:     newPwd,
	}))
	return err
}

func (s *RemoteService) Login(ctx context.Context, email, password string) (string, string, error) {
	resp, err := s.client.Login(ctx, connect.NewRequest(&authv1.LoginRequest{
		Email:    email,
		Password: password,
	}))
	if err != nil {
		return "", "", err
	}
	return resp.Msg.UserId, resp.Msg.Token, nil
}

func (s *RemoteService) Validate(ctx context.Context, tokenStr string) (string, string, string, string, bool, error) {
	resp, err := s.client.Validate(ctx, connect.NewRequest(&authv1.ValidateRequest{Token: tokenStr}))
	if err != nil {
		return "", "", "", "", false, err
	}
	// Note: Remote validation returns less info in the current proto,
	// we might need to update the proto for full consistency if name/email are needed.
	return resp.Msg.UserId, "", "", "", resp.Msg.Valid, nil
}

func (s *RemoteService) GetProfile(ctx context.Context, id string) (*authv1.Profile, error) {
	resp, err := s.client.GetProfile(ctx, connect.NewRequest(&authv1.GetProfileRequest{Id: id}))
	if err != nil {
		return nil, err
	}
	return resp.Msg.Profile, nil
}

func (s *RemoteService) UpdateProfile(ctx context.Context, profile *authv1.Profile) error {
	_, err := s.client.UpdateProfile(ctx, connect.NewRequest(&authv1.UpdateProfileRequest{Profile: profile}))
	return err
}


