package account

import (
	"context"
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
	if checkPassword(password, previous.PasswordHash) {
		return errors.New("choose a different password")
	}
	return s.repo.Activate(ctx, previous.User.ID, username, tokenHash, newPasswordHash(password), s.now)
}
