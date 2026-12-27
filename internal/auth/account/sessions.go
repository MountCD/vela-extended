package account

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"go.xchunk.org/vela/internal/auth/model"
)

func sessionHash(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}

// Login issues an opaque session. Pending accounts can use it only for setup.
func (s *Service) Login(ctx context.Context, username, password string) (User, string, error) {
	credential, err := s.verifyPassword(ctx, username, password)
	if err != nil {
		return User{}, "", err
	}
	user := credential.User
	token := randomToken()
	err = s.repo.StartSession(ctx, func() model.LoginWrite {
		now := s.now().UTC()
		kind := "full"
		expiry := now.Add(24 * time.Hour)
		if user.TemporaryExpiresAt != nil {
			kind = "setup"
			expiry = now.Add(10 * time.Minute)
			if user.TemporaryExpiresAt.Before(expiry) {
				expiry = *user.TemporaryExpiresAt
			}
		}
		return model.LoginWrite{
			ID: strings.ToLower(ulid.Make().String()), UserID: user.ID, Kind: kind, Generation: credential.Generation, TokenHash: sessionHash(token),
			CreatedAt: now, ExpiresAt: expiry,
		}
	})
	if err != nil {
		return User{}, "", err
	}
	return user, token, nil
}

// Session resolves an active account only. Setup sessions cannot authorize OIDC.
func (s *Service) Session(ctx context.Context, token string) (User, error) {
	user, err := s.repo.ResolveSession(ctx, sessionHash(token), s.now())
	if errors.Is(err, ErrUnknownUser) {
		return User{}, model.ErrInvalidCredentials
	}
	return user, err
}

// Logout revokes a single session.
func (s *Service) Logout(ctx context.Context, token string) error {
	return s.repo.DeleteSession(ctx, sessionHash(token))
}

// RevokeSessions invalidates all sessions and in-flight logins for a user.
func (s *Service) RevokeSessions(ctx context.Context, username string) (User, error) {
	return s.repo.ChangeAccount(ctx, username, model.AccountChange{}, s.now)
}

// SetDisabled changes login eligibility and revokes existing sessions.
func (s *Service) SetDisabled(ctx context.Context, username string, disabled bool) (User, error) {
	return s.repo.ChangeAccount(ctx, username, model.AccountChange{Disabled: &disabled}, s.now)
}

// ResetPassword invalidates the old password and all sessions atomically.
func (s *Service) ResetPassword(ctx context.Context, username string) (User, string, error) {
	password := randomToken()
	hash, err := (Hasher{}).Hash(ctx, password)
	if err != nil {
		return User{}, "", err
	}
	change := model.AccountChange{Password: &model.TemporaryPassword{
		PasswordHash: hash, ExpiresAt: s.now().Add(24 * time.Hour),
	}}
	user, err := s.repo.ChangeAccount(ctx, username, change, s.now)
	if err != nil {
		return User{}, "", err
	}
	return user, password, nil
}
