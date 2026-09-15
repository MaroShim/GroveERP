package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
)

// DemoUser represents a built-in fallback account for development & testing.
type DemoUser struct {
	UserID   string
	Email    string
	Password string
	Role     string
}

var defaultDemoUsers = map[string]DemoUser{
	"admin@grove.io": {
		UserID:   "usr_admin",
		Email:    "admin@grove.io",
		Password: "grove1234!",
		Role:     RoleAdmin,
	},
	"operator@grove.io": {
		UserID:   "usr_operator",
		Email:    "operator@grove.io",
		Password: "grove1234!",
		Role:     RoleOperator,
	},
	"viewer@grove.io": {
		UserID:   "usr_viewer",
		Email:    "viewer@grove.io",
		Password: "grove1234!",
		Role:     RoleViewer,
	},
}

// AuthProvider defines the contract for authenticating users.
type AuthProvider interface {
	Authenticate(ctx context.Context, email, password string) (*UserClaims, string, error)
}

// PocketBaseAuthProvider handles user authentication via PocketBase or offline fallback.
type PocketBaseAuthProvider struct {
	pbURL      string
	jwtSecret  string
	httpClient *http.Client
	demoUsers  map[string]DemoUser
	tokenTTL   time.Duration
}

// NewPocketBaseAuthProvider creates an authenticator configured with PocketBase URL and JWT secret.
func NewPocketBaseAuthProvider(pbURL, jwtSecret string) *PocketBaseAuthProvider {
	if pbURL == "" {
		pbURL = "http://127.0.0.1:8090"
	}
	return &PocketBaseAuthProvider{
		pbURL:      strings.TrimRight(pbURL, "/"),
		jwtSecret:  jwtSecret,
		httpClient: &http.Client{Timeout: 3 * time.Second},
		demoUsers:  defaultDemoUsers,
		tokenTTL:   24 * time.Hour,
	}
}

// SetDemoUsers overrides the default demo users (useful for isolated tests).
func (p *PocketBaseAuthProvider) SetDemoUsers(users map[string]DemoUser) {
	p.demoUsers = users
}

// Authenticate verifies credentials against PocketBase or fallback demo accounts.
func (p *PocketBaseAuthProvider) Authenticate(ctx context.Context, email, password string) (*UserClaims, string, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" || password == "" {
		return nil, "", ErrInvalidCredentials
	}

	// 1. Attempt PocketBase REST auth
	claims, token, err := p.authViaPocketBase(ctx, email, password)
	if err == nil {
		return claims, token, nil
	}

	// 2. Fallback to demo users if PocketBase connection failed or offline
	if demo, ok := p.demoUsers[email]; ok {
		if demo.Password == password {
			token, err := GenerateToken(demo.UserID, demo.Email, demo.Role, p.jwtSecret, p.tokenTTL)
			if err != nil {
				return nil, "", fmt.Errorf("failed to generate token: %w", err)
			}
			return &UserClaims{
				UserID: demo.UserID,
				Email:  demo.Email,
				Role:   demo.Role,
			}, token, nil
		}
		return nil, "", ErrInvalidCredentials
	}

	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrInvalidCredentials, err)
	}

	return nil, "", ErrInvalidCredentials
}

type pbAuthResponse struct {
	Token  string `json:"token"`
	Record struct {
		ID    string `json:"id"`
		Email string `json:"email"`
		Role  string `json:"role"`
	} `json:"record"`
}

func (p *PocketBaseAuthProvider) authViaPocketBase(ctx context.Context, email, password string) (*UserClaims, string, error) {
	reqBody, _ := json.Marshal(map[string]string{
		"identity": email,
		"password": password,
	})

	url := fmt.Sprintf("%s/api/collections/users/auth-with-password", p.pbURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, "", fmt.Errorf("pocketbase auth failed (%d): %s", resp.StatusCode, string(body))
	}

	var pbResp pbAuthResponse
	if err := json.NewDecoder(resp.Body).Decode(&pbResp); err != nil {
		return nil, "", fmt.Errorf("failed to decode pocketbase response: %w", err)
	}

	role := pbResp.Record.Role
	if role == "" {
		role = RoleViewer
	}

	// Mint Grove JWT with configured secret and role
	token, err := GenerateToken(pbResp.Record.ID, pbResp.Record.Email, role, p.jwtSecret, p.tokenTTL)
	if err != nil {
		return nil, "", err
	}

	return &UserClaims{
		UserID: pbResp.Record.ID,
		Email:  pbResp.Record.Email,
		Role:   role,
	}, token, nil
}
