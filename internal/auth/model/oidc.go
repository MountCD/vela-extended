package model

import "errors"

// AuthRequest is a persisted authorization request. Timestamps are Unix milliseconds.
type AuthRequest struct {
	ID, ClientID, RedirectURI, Scopes, State, Nonce, CodeChallenge string
	BindingHash, CodeHash                                          []byte
	ForceLogin                                                     bool
	SessionID                                                      *string
	CodeExpiresAt, CodeUsedAt                                      *int64
	CreatedAt, ExpiresAt                                           int64
}

// AccessToken is the server-side record for an opaque token.
type AccessToken struct {
	ID, SessionID, AuthRequestID string
	CreatedAt, ExpiresAt         int64
}

// SigningKey is a stored signing key with its creation and retirement times.
type SigningKey struct {
	ID        string
	PKCS8     []byte
	CreatedAt int64
	RetiredAt *int64
}

// ErrExpiredRequest indicates an unavailable browser authorization request.
var ErrExpiredRequest = errors.New("authorization request unavailable")

// ReusedCode marks a rejected repeat use and carries the account ID for audit.
type ReusedCode struct{ AccountID string }

func (ReusedCode) Error() string { return ErrExpiredRequest.Error() }

// Unwrap preserves the generic authorization failure.
func (ReusedCode) Unwrap() error { return ErrExpiredRequest }
