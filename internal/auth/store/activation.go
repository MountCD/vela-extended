package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"go.xchunk.org/vela/internal/auth/model"
)

// SetupCredentials returns the password material for an unexpired setup session.
func (s *Store) SetupCredentials(ctx context.Context, tokenHash []byte, now time.Time) (model.Credentials, error) {
	var credential model.Credentials
	err := s.db.QueryRowContext(ctx, `SELECT users.id,password_hash FROM users JOIN sessions ON users.id=sessions.user_id
 WHERE token_hash=? AND kind='setup' AND expires_at>? AND temporary_expires_at>? AND disabled=0`, tokenHash, now.UnixMilli(), now.UnixMilli()).
		Scan(&credential.User.ID, &credential.PasswordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Credentials{}, model.ErrInvalidCredentials
	}
	if err != nil {
		return model.Credentials{}, fmt.Errorf("read activation session: %w", err)
	}
	return credential, nil
}

// Activate replaces the password and removes setup sessions atomically.
func (s *Store) Activate(ctx context.Context, id, username string, tokenHash []byte, passwordHash string, clock func() time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin activation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := clock().UnixMilli()
	result, err := tx.ExecContext(ctx, `UPDATE users SET username=coalesce(nullif(?,''),username),password_hash=?,
 temporary_expires_at=NULL,updated_at=?,generation=generation+1 WHERE id=? AND disabled=0 AND temporary_expires_at>?
 AND EXISTS (SELECT 1 FROM sessions WHERE user_id=users.id AND token_hash=? AND kind='setup' AND expires_at>?)`, username, passwordHash, now, id, now, tokenHash, now)
	if err != nil {
		return fmt.Errorf("activate user: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check activation: %w", err)
	}
	if count != 1 {
		return model.ErrInvalidCredentials
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", id); err != nil {
		return fmt.Errorf("revoke setup sessions: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit activation: %w", err)
	}
	return nil
}
