// Package model holds identity data shared by the account service and store.
package model

import (
	"errors"
	"time"
)

// ErrInvalidCredentials is shared by all rejected authentication attempts.
var ErrInvalidCredentials = errors.New("invalid credentials")

// ErrInvalidUsername indicates an invalid account name.
var ErrInvalidUsername = errors.New("invalid username")

// ErrUnknownUser indicates an absent account in the local admin interface.
var ErrUnknownUser = errors.New("unknown user")

// ErrUnknownSession indicates that no matching session belongs to the account.
var ErrUnknownSession = errors.New("unknown session")

// User is the public account metadata, excluding credentials.
type User struct {
	ID                 string `json:"id"`
	CreatedAt          time.Time
	LastLoginAt        *time.Time
	Username           string     `json:"username"`
	Disabled           bool       `json:"disabled"`
	TemporaryExpiresAt *time.Time `json:"temporary_expires_at,omitempty"`
}

// Credentials carries the password material read from the store for verification.
type Credentials struct {
	User         User
	PasswordHash string
	Generation   int64
}

// Session carries session metadata without the browser token.
type Session struct {
	ID, UserID, Kind, AMR, UserAgent           string
	AuthTime, CreatedAt, LastSeenAt, ExpiresAt time.Time
}

// LoginWrite carries the guarded login update and session insert.
type LoginWrite struct {
	Session
	Username, RehashedPassword string
	Generation                 int64
	TokenHash                  []byte
}

// ErrNotSignedIn indicates an absent or expired session.
var ErrNotSignedIn = errors.New("not signed in")

// ErrUsernameTaken indicates a conflicting username.
var ErrUsernameTaken = errors.New("username already taken")

// TemporaryPassword carries password material and its expiration.
type TemporaryPassword struct {
	PasswordHash string
	ExpiresAt    time.Time
}

// AccountChange describes an administrative change that revokes sessions.
type AccountChange struct {
	Disabled *bool
	Password *TemporaryPassword
}

// CredentialChange describes either a rename or a password and token rotation.
type CredentialChange struct {
	Username, PasswordHash string
	NewTokenHash           []byte
}
