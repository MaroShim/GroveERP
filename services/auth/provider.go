package auth

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
)

const (
	DefaultServerSalt = "grove-server-auth-salt-key-2026"
)

// DemoUser represents a built-in account configuration for development & initial bootstrap.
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

// ComputeClientHash computes the SHA-256 client-side pre-hash for (email:password).
// This matches standard browser WebCrypto API: hex(sha256(email + ":" + password)).
func ComputeClientHash(email, password string) string {
	normalized := strings.ToLower(strings.TrimSpace(email)) + ":" + password
	h := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(h[:])
}

// ComputeServerHash computes the HMAC-SHA256 server hash using the server secret key.
func ComputeServerHash(clientHash, serverSecret string) string {
	mac := hmac.New(sha256.New, []byte(serverSecret))
	mac.Write([]byte(clientHash))
	return hex.EncodeToString(mac.Sum(nil))
}

// InProcessUser represents a fast in-memory user record with pre-computed server password hash.
type InProcessUser struct {
	UserID             string
	Email              string
	ServerPasswordHash string
	Role               string
}

// AuthProvider defines the contract for authenticating users.
type AuthProvider interface {
	Authenticate(ctx context.Context, email, credential string) (*UserClaims, string, error)
}

// InProcessAuthProvider implements Stage 3 In-Process, Zero-Hop authentication.
// It supports client-side pre-hashes and constant-time server hash verification.
type InProcessAuthProvider struct {
	mu           sync.RWMutex
	jwtSecret    string
	serverSecret string
	tokenTTL     time.Duration
	users        map[string]InProcessUser
}

// NewInProcessAuthProvider creates a zero-hop in-process authentication provider.
func NewInProcessAuthProvider(jwtSecret, serverSecret string) *InProcessAuthProvider {
	if serverSecret == "" {
		serverSecret = DefaultServerSalt
	}

	p := &InProcessAuthProvider{
		jwtSecret:    jwtSecret,
		serverSecret: serverSecret,
		tokenTTL:     24 * time.Hour,
		users:        make(map[string]InProcessUser),
	}

	// Initialize default demo users with pre-computed server password hashes
	for _, du := range defaultDemoUsers {
		cHash := ComputeClientHash(du.Email, du.Password)
		sHash := ComputeServerHash(cHash, serverSecret)
		p.users[du.Email] = InProcessUser{
			UserID:             du.UserID,
			Email:              du.Email,
			ServerPasswordHash: sHash,
			Role:               du.Role,
		}
	}

	return p
}

// RegisterUser adds or updates an in-process user record.
func (p *InProcessAuthProvider) RegisterUser(userID, email, role, plainPassword string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	normEmail := strings.ToLower(strings.TrimSpace(email))
	cHash := ComputeClientHash(normEmail, plainPassword)
	sHash := ComputeServerHash(cHash, p.serverSecret)

	p.users[normEmail] = InProcessUser{
		UserID:             userID,
		Email:              normEmail,
		ServerPasswordHash: sHash,
		Role:               role,
	}
}

// RegisterUserWithClientHash adds or updates a user using an already computed client pre-hash.
func (p *InProcessAuthProvider) RegisterUserWithClientHash(userID, email, role, clientHash string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	normEmail := strings.ToLower(strings.TrimSpace(email))
	sHash := ComputeServerHash(clientHash, p.serverSecret)

	p.users[normEmail] = InProcessUser{
		UserID:             userID,
		Email:              normEmail,
		ServerPasswordHash: sHash,
		Role:               role,
	}
}

// Authenticate verifies credentials in sub-microseconds without network I/O.
// Credential can be either a 64-character hex client pre-hash or plain password (backward compatible).
func (p *InProcessAuthProvider) Authenticate(ctx context.Context, email, credential string) (*UserClaims, string, error) {
	normEmail := strings.ToLower(strings.TrimSpace(email))
	if normEmail == "" || credential == "" {
		return nil, "", ErrInvalidCredentials
	}

	p.mu.RLock()
	user, exists := p.users[normEmail]
	p.mu.RUnlock()

	if !exists {
		return nil, "", ErrInvalidCredentials
	}

	// Resolve client hash (dual-mode: pre-hash vs plain password)
	var clientHash string
	if len(credential) == 64 && isHexString(credential) {
		clientHash = credential
	} else {
		clientHash = ComputeClientHash(normEmail, credential)
	}

	// Constant-time server hash comparison
	computedServerHash := ComputeServerHash(clientHash, p.serverSecret)
	if subtle.ConstantTimeCompare([]byte(user.ServerPasswordHash), []byte(computedServerHash)) != 1 {
		return nil, "", ErrInvalidCredentials
	}

	// Mint JWT token
	token, err := GenerateToken(user.UserID, user.Email, user.Role, p.jwtSecret, p.tokenTTL)
	if err != nil {
		return nil, "", fmt.Errorf("failed to generate token: %w", err)
	}

	return &UserClaims{
		UserID: user.UserID,
		Email:  user.Email,
		Role:   user.Role,
	}, token, nil
}

func isHexString(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

// PocketBaseAuthProvider provides legacy external HTTP-based PocketBase authentication.
type PocketBaseAuthProvider struct {
	pbURL      string
	jwtSecret  string
	httpClient *http.Client
	fallback   *InProcessAuthProvider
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
		fallback:   NewInProcessAuthProvider(jwtSecret, DefaultServerSalt),
	}
}

// Authenticate verifies credentials against PocketBase, falling back to InProcess auth on failure.
func (p *PocketBaseAuthProvider) Authenticate(ctx context.Context, email, credential string) (*UserClaims, string, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" || credential == "" {
		return nil, "", ErrInvalidCredentials
	}

	// Attempt PocketBase REST auth
	claims, token, err := p.authViaPocketBase(ctx, email, credential)
	if err == nil {
		return claims, token, nil
	}

	// Fallback to in-process auth
	return p.fallback.Authenticate(ctx, email, credential)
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

	token, err := GenerateToken(pbResp.Record.ID, pbResp.Record.Email, role, p.jwtSecret, 24*time.Hour)
	if err != nil {
		return nil, "", err
	}

	return &UserClaims{
		UserID: pbResp.Record.ID,
		Email:  pbResp.Record.Email,
		Role:   role,
	}, token, nil
}
