package auth

import (
	"context"
	authv1 "ms2/internal/gen/proto/auth/v1"
	"ms2/internal/gen/proto/auth/v1/authv1connect"
	"net/http"

	"connectrpc.com/connect"
)

// NewHandler returns a new Connect-RPC handler for the Auth service.
func NewHandler(svc Service) (string, http.Handler) {
	return authv1connect.NewAuthServiceHandler(&AuthHandler{svc: svc})
}

type AuthHandler struct {
	svc Service
}

func (h *AuthHandler) Register(ctx context.Context, req *connect.Request[authv1.RegisterRequest]) (*connect.Response[authv1.RegisterResponse], error) {
	usrID, token, err := h.svc.Register(ctx, req.Msg.Email, req.Msg.Password, req.Msg.Name)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&authv1.RegisterResponse{UserId: usrID, Token: token}), nil
}

func (h *AuthHandler) Login(ctx context.Context, req *connect.Request[authv1.LoginRequest]) (*connect.Response[authv1.LoginResponse], error) {
	usrID, token, err := h.svc.Login(ctx, req.Msg.Email, req.Msg.Password)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&authv1.LoginResponse{UserId: usrID, Token: token}), nil
}

func (h *AuthHandler) Validate(ctx context.Context, req *connect.Request[authv1.ValidateRequest]) (*connect.Response[authv1.ValidateResponse], error) {
	usrID, _, _, _, valid, err := h.svc.Validate(ctx, req.Msg.Token)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&authv1.ValidateResponse{UserId: usrID, Valid: valid}), nil
}

func (h *AuthHandler) Logout(ctx context.Context, req *connect.Request[authv1.LogoutRequest]) (*connect.Response[authv1.LogoutResponse], error) {
	if err := h.svc.Logout(ctx, req.Msg.Token); err != nil {
		return nil, err
	}
	return connect.NewResponse(&authv1.LogoutResponse{Success: true}), nil
}

func (h *AuthHandler) ChangePassword(ctx context.Context, req *connect.Request[authv1.ChangePasswordRequest]) (*connect.Response[authv1.ChangePasswordResponse], error) {
	if err := h.svc.ChangePassword(ctx, req.Msg.UserId, req.Msg.CurrentPassword, req.Msg.NewPassword); err != nil {
		return nil, err
	}
	return connect.NewResponse(&authv1.ChangePasswordResponse{Success: true}), nil
}

func (h *AuthHandler) GetProfile(ctx context.Context, req *connect.Request[authv1.GetProfileRequest]) (*connect.Response[authv1.GetProfileResponse], error) {
	p, err := h.svc.GetProfile(ctx, req.Msg.Id)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&authv1.GetProfileResponse{
		Profile: &authv1.Profile{
			Id:    p.Id,
			Email: p.Email,
			Name:  p.Name,
		},
	}), nil
}

func (h *AuthHandler) UpdateProfile(ctx context.Context, req *connect.Request[authv1.UpdateProfileRequest]) (*connect.Response[authv1.UpdateProfileResponse], error) {
	err := h.svc.UpdateProfile(ctx, req.Msg.Profile)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&authv1.UpdateProfileResponse{Success: true}), nil
}

func (h *AuthHandler) VerifyEmail(ctx context.Context, req *connect.Request[authv1.VerifyEmailRequest]) (*connect.Response[authv1.VerifyEmailResponse], error) {
	if err := h.svc.VerifyEmail(ctx, req.Msg.Token); err != nil {
		return nil, err
	}
	return connect.NewResponse(&authv1.VerifyEmailResponse{Success: true}), nil
}

func (h *AuthHandler) ForgotPassword(ctx context.Context, req *connect.Request[authv1.ForgotPasswordRequest]) (*connect.Response[authv1.ForgotPasswordResponse], error) {
	if err := h.svc.ForgotPassword(ctx, req.Msg.Email); err != nil {
		return nil, err
	}
	return connect.NewResponse(&authv1.ForgotPasswordResponse{Success: true}), nil
}

func (h *AuthHandler) ResetPassword(ctx context.Context, req *connect.Request[authv1.ResetPasswordRequest]) (*connect.Response[authv1.ResetPasswordResponse], error) {
	if err := h.svc.ResetPassword(ctx, req.Msg.Token, req.Msg.NewPassword); err != nil {
		return nil, err
	}
	return connect.NewResponse(&authv1.ResetPasswordResponse{Success: true}), nil
}


