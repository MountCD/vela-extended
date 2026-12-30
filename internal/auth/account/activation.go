package account

import (
	"context"
	"crypto/subtle"
	"net/netip"
	"time"

	"go.xchunk.org/vela/internal/auth/model"
)

// SetupInput carries the requested account credentials and trusted client address.
type SetupInput struct {
	Username, Password, ConfirmPassword string
	IP                                  netip.Addr
}

// FinishSetup replaces temporary credentials and issues a full session atomically.
func (s *Service) FinishSetup(ctx context.Context, token string, in SetupInput) (Session, string, error) {
	tokenHash := sessionHash(token)
	previous, setup, err := s.repo.SessionCredentials(ctx, tokenHash, "setup", s.now, s.idle, false)
	if err != nil {
		return Session{}, "", err
	}
	username := in.Username
	if username == "" {
		username = previous.User.Username
	}
	if !validUsername.MatchString(username) {
		return Session{}, "", ErrInvalidUsername
	}
	if err = checkConfirmed(in.Password, in.ConfirmPassword, username); err != nil {
		return Session{}, "", err
	}
	finish, err := s.reservePassword(in.IP, previous.User.Username)
	if err != nil {
		return Session{}, "", err
	}
	defer finish(false)
	same, _, err := (Hasher{}).Verify(ctx, in.Password, previous.PasswordHash)
	if err != nil {
		return Session{}, "", err
	}
	if same {
		return Session{}, "", ErrWeakPassword{"Choose a different password."}
	}
	hash, err := (Hasher{}).Hash(ctx, in.Password)
	if err != nil {
		return Session{}, "", err
	}
	newToken := randomToken()
	session, err := s.repo.FinishSetup(ctx, tokenHash, previous, username, hash, sessionHash(newToken), s.now,
		func(now time.Time) model.Session { return s.newFullSession(previous.User.ID, setup.UserAgent, now) })
	if err != nil {
		return Session{}, "", err
	}
	return session, newToken, nil
}

func checkConfirmed(password, confirmation, username string) error {
	if err := CheckNew(password, username); err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(password), []byte(confirmation)) != 1 {
		return ErrWeakPassword{"The passwords do not match."}
	}
	return nil
}
