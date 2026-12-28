// Package account implements the Vela Auth account and session rules.
package account

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"go.xchunk.org/vela/internal/auth/model"
)

// User is the public account metadata.
type User = model.User

// ErrInvalidUsername indicates an invalid account name.
var ErrInvalidUsername = model.ErrInvalidUsername

// ErrUnknownUser indicates an absent local account.
var ErrUnknownUser = model.ErrUnknownUser

// Repository describes the persistence operations needed by the account service.
type Repository interface {
	Info(context.Context, string) (model.User, error)
	List(context.Context) ([]model.User, error)
	InsertUser(context.Context, model.User, string, time.Time) error
	Credentials(context.Context, string) (model.Credentials, error)
	StartSession(context.Context, func() model.LoginWrite) error
	SessionCredentials(context.Context, []byte, string, func() time.Time, time.Duration, bool) (model.Credentials, model.Session, error)
	ListSessions(context.Context, string, time.Time, time.Duration) ([]model.Session, error)
	RevokeSession(context.Context, string, string) error
	RevokeBrowserSessions(context.Context, []byte, string, func() time.Time, time.Duration) error
	RevokeOthers(context.Context, string, string, func() time.Time, time.Duration) error
	DeleteSession(context.Context, []byte) error
	FinishSetup(context.Context, []byte, model.Credentials, string, string, []byte, func() time.Time, func(time.Time) model.Session) (model.Session, error)
	ChangeCredentials(context.Context, []byte, model.Credentials, model.CredentialChange, func() time.Time, time.Duration) error
	ChangeAccount(context.Context, string, model.AccountChange, func() time.Time) (model.User, error)
}

// Service owns account and session behavior.
type Service struct {
	repo           Repository
	now            func() time.Time
	limiter        *Limiter
	idle, lifetime time.Duration
}

// New constructs the service with an injectable clock.
func New(repo Repository, now func() time.Time) *Service {
	return NewWithSessionLimits(repo, now, 7*24*time.Hour, 30*24*time.Hour)
}

// NewWithSessionLimits constructs the service with configured session limits.
func NewWithSessionLimits(repo Repository, now func() time.Time, idle, lifetime time.Duration) *Service {
	return &Service{repo: repo, now: now, limiter: NewLimiter(now), idle: idle, lifetime: lifetime}
}

// ErrInvalidCredentials is shared by rejected password authentication attempts.
var ErrInvalidCredentials = model.ErrInvalidCredentials

// ErrNotSignedIn indicates an absent or expired session.
var ErrNotSignedIn = model.ErrNotSignedIn

// ErrUsernameTaken indicates a conflicting username.
var ErrUsernameTaken = model.ErrUsernameTaken

// ErrThrottled reports when the client may retry a password check.
type ErrThrottled struct{ RetryAfter time.Duration }

func (e ErrThrottled) Error() string { return "Too many failed attempts. Try again later." }

func (s *Service) reservePassword(ip netip.Addr, username string) (func(bool), error) {
	finish, wait := s.limiter.Reserve(ip, username)
	if finish == nil {
		return nil, ErrThrottled{RetryAfter: wait}
	}
	return finish, nil
}

var validUsername = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// Info looks up one account by its current login.
func (s *Service) Info(ctx context.Context, username string) (User, error) {
	return s.repo.Info(ctx, username)
}

// List returns account metadata in login order.
func (s *Service) List(ctx context.Context) ([]User, error) {
	return s.repo.List(ctx)
}

func newID(now time.Time) string {
	return strings.ToLower(ulid.MustNew(ulid.Timestamp(now), rand.Reader).String())
}

func randomToken() string {
	raw := make([]byte, 32)
	rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

// Create generates a temporary password and returns it only after insertion.
func (s *Service) Create(ctx context.Context, username string) (User, string, error) {
	if !validUsername.MatchString(username) {
		return User{}, "", ErrInvalidUsername
	}
	password := randomToken()
	hash, err := (Hasher{}).Hash(ctx, password)
	if err != nil {
		return User{}, "", err
	}
	now := s.now().UTC().Truncate(time.Millisecond)
	expiry := now.Add(24 * time.Hour)
	user := User{ID: newID(now), Username: username, CreatedAt: now, TemporaryExpiresAt: &expiry}
	if err := s.repo.InsertUser(ctx, user, hash, now); err != nil {
		return User{}, "", err
	}
	return user, password, nil
}

// ReserveDirectoryLookup shares the authentication IP bucket for client-secret checks.
func (s *Service) ReserveDirectoryLookup(ip netip.Addr) (func(bool), error) {
	return s.reservePassword(ip, "")
}

// ValidateUsername checks the account name syntax.
func ValidateUsername(name string) error {
	if !validUsername.MatchString(name) {
		return ErrInvalidUsername
	}
	return nil
}
