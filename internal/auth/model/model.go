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

// User is the public account metadata, excluding credentials.
type User struct {
	ID                 string     `json:"id"`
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

// LoginWrite carries the guarded login update and session insert.
type LoginWrite struct {
	ID, UserID, Kind     string
	Generation           int64
	TokenHash            []byte
	CreatedAt, ExpiresAt time.Time
}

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
