package account

import (
	"context"
	"crypto/subtle"
	"net/netip"

	"go.xchunk.org/vela/internal/auth/model"
)

// ChangePasswordInput carries the current password and the confirmed replacement.
type ChangePasswordInput struct {
	CurrentPassword, NewPassword, ConfirmPassword string
	IP                                            netip.Addr
}

// ChangePassword rotates the current session token and revokes other sessions.
func (s *Service) ChangePassword(ctx context.Context, token string, in ChangePasswordInput) (string, error) {
	tokenHash := sessionHash(token)
	expected, err := s.reenterPassword(ctx, tokenHash, in.CurrentPassword, in.IP)
	if err != nil {
		return "", err
	}
	if err = checkConfirmed(in.NewPassword, in.ConfirmPassword, expected.User.Username); err != nil {
		return "", err
	}
	// Both inputs passed password validation before reaching this point.
	oldPassword, _ := normalizePassword(in.CurrentPassword)
	newPassword, _ := normalizePassword(in.NewPassword)
	if subtle.ConstantTimeCompare([]byte(oldPassword), []byte(newPassword)) == 1 {
		return "", ErrWeakPassword{"Choose a different password."}
	}
	hash, err := (Hasher{}).Hash(ctx, in.NewPassword)
	if err != nil {
		return "", err
	}
	newToken := randomToken()
	if err = s.repo.ChangeCredentials(ctx, tokenHash, expected, model.CredentialChange{
		PasswordHash: hash, NewTokenHash: sessionHash(newToken),
	}, s.now, s.idle); err != nil {
		return "", err
	}
	return newToken, nil
}

// ChangeUsername updates the name without invalidating existing sessions.
func (s *Service) ChangeUsername(ctx context.Context, token, newName, password string, ip netip.Addr) error {
	tokenHash := sessionHash(token)
	expected, err := s.reenterPassword(ctx, tokenHash, password, ip)
	if err != nil {
		return err
	}
	if !validUsername.MatchString(newName) {
		return ErrInvalidUsername
	}
	return s.repo.ChangeCredentials(ctx, tokenHash, expected, model.CredentialChange{Username: newName}, s.now, s.idle)
}

func (s *Service) reenterPassword(ctx context.Context, tokenHash []byte, password string, ip netip.Addr) (model.Credentials, error) {
	expected, _, err := s.repo.SessionCredentials(ctx, tokenHash, "full", s.now, s.idle, false)
	if err != nil {
		return model.Credentials{}, err
	}
	username := expected.User.Username
	finish, err := s.reservePassword(ip, username)
	if err != nil {
		return model.Credentials{}, err
	}
	defer finish(false)
	ok, _, err := (Hasher{}).Verify(ctx, password, expected.PasswordHash)
	if err != nil {
		return model.Credentials{}, err
	}
	if !ok {
		finish(true)
		return model.Credentials{}, ErrInvalidCredentials
	}
	return expected, nil
}
