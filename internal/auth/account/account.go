// Package account implements the Vela Auth account and session rules.
package account

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"regexp"
	"time"

	"github.com/oklog/ulid/v2"
	"golang.org/x/crypto/argon2"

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
	InsertUser(context.Context, model.User, []byte, []byte, time.Time) error
	Credentials(context.Context, string) (model.Credentials, error)
	StartSession(context.Context, func() model.LoginWrite) error
	ResolveSession(context.Context, []byte, time.Time) (model.User, error)
	DeleteSession(context.Context, []byte) error
	SetupCredentials(context.Context, []byte, time.Time) (model.Credentials, error)
	Activate(context.Context, string, string, []byte, []byte, []byte, func() time.Time) error
	ChangeAccount(context.Context, string, model.AccountChange, func() time.Time) (model.User, error)
}

// Service owns account and session behavior.
type Service struct {
	repo Repository
	now  func() time.Time
}

// New constructs the service with an injectable clock.
func New(repo Repository, now func() time.Time) *Service {
	return &Service{repo: repo, now: now}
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

func randomToken() string {
	raw := make([]byte, 32)
	rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func hashPassword(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 3, 64*1024, 4, 32)
}

func temporaryPassword() (string, []byte, []byte) {
	password := randomToken()
	salt := make([]byte, 16)
	rand.Read(salt)
	return password, hashPassword(password, salt), salt
}

// Create generates a temporary password and returns it only after insertion.
func (s *Service) Create(ctx context.Context, username string) (User, string, error) {
	if !validUsername.MatchString(username) {
		return User{}, "", ErrInvalidUsername
	}
	password, hash, salt := temporaryPassword()
	now := s.now().UTC().Truncate(time.Millisecond)
	expiry := now.Add(24 * time.Hour)
	user := User{ID: ulid.Make().String(), Username: username, TemporaryExpiresAt: &expiry}
	if err := s.repo.InsertUser(ctx, user, hash, salt, now); err != nil {
		return User{}, "", err
	}
	return user, password, nil
}

func (s *Service) verifyPassword(ctx context.Context, username, password string) (model.Credentials, error) {
	if len(password) > 1024 {
		return model.Credentials{}, model.ErrInvalidCredentials
	}
	credential, err := s.repo.Credentials(ctx, username)
	if err != nil {
		return model.Credentials{}, err
	}
	salt := credential.Salt
	// Run the same expensive check even for an unknown account.
	if len(salt) == 0 {
		salt = make([]byte, 16)
	}
	user := credential.User
	if subtle.ConstantTimeCompare(hashPassword(password, salt), credential.Hash) != 1 || user.Disabled ||
		(user.TemporaryExpiresAt != nil && s.now().UnixMilli() >= user.TemporaryExpiresAt.UnixMilli()) {
		return model.Credentials{}, model.ErrInvalidCredentials
	}
	return credential, nil
}
