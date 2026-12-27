package account

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"time"

	"go.xchunk.org/vela/internal/auth/model"
)

// AuthRequest is an authorization request associated with a browser.
type AuthRequest = model.AuthRequest

// ErrExpiredRequest is shared by unavailable or unbound authorization requests.
var ErrExpiredRequest = model.ErrExpiredRequest

// AuthRequestRepository stores browser-bound authorization requests.
type AuthRequestRepository interface {
	CreateAuthRequest(context.Context, model.AuthRequest) error
	AuthRequestByID(context.Context, string) (model.AuthRequest, error)
	CompleteAuthRequest(context.Context, string, string, func() time.Time, time.Duration) error
}

// AuthRequests provides operations on pending authorization requests.
type AuthRequests struct {
	repo AuthRequestRepository
	now  func() time.Time
	idle time.Duration
}

// NewAuthRequests constructs a browser-binding service.
func NewAuthRequests(repo AuthRequestRepository, now func() time.Time, idle time.Duration) *AuthRequests {
	return &AuthRequests{repo: repo, now: now, idle: idle}
}

// ValidBinding reports whether a flow cookie encodes 32 bytes.
func ValidBinding(binding string) bool {
	if len(binding) != 43 {
		return false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(binding)
	return err == nil && len(decoded) == 32
}

// NewBinding creates a flow cookie value.
func NewBinding() string { return randomToken() }

// Create stores a fresh pending request bound to the browser.
func (a *AuthRequests) Create(ctx context.Context, request AuthRequest, binding string) (AuthRequest, error) {
	if !ValidBinding(binding) {
		return AuthRequest{}, ErrExpiredRequest
	}
	now := a.now()
	request.ID = newID(now)
	request.BindingHash = sessionHash(binding)
	request.SessionID, request.CodeHash, request.CodeExpiresAt, request.CodeUsedAt = nil, nil, nil, nil
	request.CreatedAt, request.ExpiresAt = now.UnixMilli(), now.Add(30*time.Minute).UnixMilli()
	if err := a.repo.CreateAuthRequest(ctx, request); err != nil {
		return AuthRequest{}, err
	}
	return request, nil
}

// ByID looks up a pending request and verifies its browser binding.
func (a *AuthRequests) ByID(ctx context.Context, id, binding string) (AuthRequest, error) {
	if id == "" || !ValidBinding(binding) {
		return AuthRequest{}, ErrExpiredRequest
	}
	request, err := a.repo.AuthRequestByID(ctx, id)
	if err != nil {
		return AuthRequest{}, err
	}
	if subtle.ConstantTimeCompare(request.BindingHash, sessionHash(binding)) != 1 ||
		request.ExpiresAt <= a.now().UnixMilli() || request.SessionID != nil || request.CodeUsedAt != nil {
		return AuthRequest{}, ErrExpiredRequest
	}
	return request, nil
}

// Complete associates a validated pending request with a live full session.
func (a *AuthRequests) Complete(ctx context.Context, id, sessionID string) error {
	return a.repo.CompleteAuthRequest(ctx, id, sessionID, a.now, a.idle)
}
