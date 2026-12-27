package account

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"unicode/utf8"
)

// Activate consumes a temporary session and replaces the password and optional
// login in one transaction. A successful setup requires a fresh login.
func (s *Service) Activate(ctx context.Context, token, username, password string) error {
	if username != "" && !validUsername.MatchString(username) {
		return ErrInvalidUsername
	}
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 15 || len(password) > 1024 {
		return errors.New("password must contain at least 15 characters and at most 1024 bytes")
	}
	tokenHash := sessionHash(token)
	previous, err := s.repo.SetupCredentials(ctx, tokenHash, s.now())
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(hashPassword(password, previous.Salt), previous.Hash) == 1 {
		return errors.New("choose a different password")
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	return s.repo.Activate(ctx, previous.User.ID, username, tokenHash, hashPassword(password, salt), salt, s.now)
}
