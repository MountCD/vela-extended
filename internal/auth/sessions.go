package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"
)

func sessionHash(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}

// Login issues an opaque session. Pending accounts can use it only for setup.
func (s *Store) Login(ctx context.Context, username, password string) (User, string, error) {
	user, err := s.verifyPassword(ctx, username, password)
	if err != nil {
		return User{}, "", err
	}
	token := randomToken()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, "", fmt.Errorf("begin login: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := s.now().UTC()
	// Recheck the generation after hashing outside the transaction. A concurrent
	// reset or revocation must invalidate this attempt as well as old sessions.
	result, err := tx.ExecContext(ctx, "UPDATE users SET last_login_at=? WHERE id=? AND generation=? AND (temporary_expires_at IS NULL OR temporary_expires_at>?)", now.UnixMilli(), user.ID, user.generation, now.UnixMilli())
	if err != nil {
		return User{}, "", fmt.Errorf("record login: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return User{}, "", fmt.Errorf("check login: %w", err)
	}
	if n != 1 {
		return User{}, "", ErrInvalidCredentials
	}
	expiry := now.Add(24 * time.Hour)
	if user.TemporaryExpiresAt != nil {
		expiry = now.Add(10 * time.Minute)
		if user.TemporaryExpiresAt.Before(expiry) {
			expiry = *user.TemporaryExpiresAt
		}
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO sessions(id_hash,user_id,created_at,expires_at) VALUES(?,?,?,?)", sessionHash(token), user.ID, now.UnixMilli(), expiry.UnixMilli())
	if err != nil {
		return User{}, "", fmt.Errorf("create session: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return User{}, "", fmt.Errorf("commit login: %w", err)
	}
	return user, token, nil
}

// Session resolves an active account only. Setup sessions cannot authorize OIDC.
func (s *Store) Session(ctx context.Context, token string) (User, error) {
	user, err := scanUser(s.db.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users JOIN sessions ON users.id=sessions.user_id WHERE id_hash=? AND expires_at>? AND disabled=0 AND temporary_expires_at IS NULL", sessionHash(token), s.now().UnixMilli()))
	if errors.Is(err, ErrUnknownUser) {
		return User{}, ErrInvalidCredentials
	}
	return user, err
}

// Logout revokes a single session.
func (s *Store) Logout(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE id_hash=?", sessionHash(token))
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

// RevokeSessions invalidates all sessions and in-flight logins for a user.
func (s *Store) RevokeSessions(ctx context.Context, username string) (User, error) {
	return s.change(ctx, username, "generation=generation+1")
}

// SetDisabled changes login eligibility and revokes existing sessions.
func (s *Store) SetDisabled(ctx context.Context, username string, disabled bool) (User, error) {
	return s.change(ctx, username, "generation=generation+1, disabled=?", disabled)
}

// ResetPassword invalidates the old password and all sessions atomically.
func (s *Store) ResetPassword(ctx context.Context, username string) (User, string, error) {
	password, hash, salt := temporaryPassword()
	user, err := s.change(ctx, username, "generation=generation+1, password_hash=?, salt=?, temporary_expires_at=?", hash, salt, s.now().Add(24*time.Hour).UnixMilli())
	if err != nil {
		return User{}, "", err
	}
	return user, password, nil
}

func (s *Store) change(ctx context.Context, username, fields string, args ...any) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, fmt.Errorf("begin account change: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	args = append(args, s.now().UnixMilli(), username)
	user, err := scanUser(tx.QueryRowContext(ctx, "UPDATE users SET "+fields+",updated_at=? WHERE username=? RETURNING "+userColumns, args...))
	if err != nil {
		return User{}, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", user.ID); err != nil {
		return User{}, fmt.Errorf("revoke sessions: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return User{}, fmt.Errorf("commit account change: %w", err)
	}
	return user, nil
}
