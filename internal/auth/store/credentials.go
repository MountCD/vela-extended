package store

import (
	"context"
	"fmt"
	"time"

	"go.xchunk.org/vela/internal/auth/model"
)

// ChangeCredentials rechecks the verified snapshot and applies the change atomically.
func (s *Store) ChangeCredentials(ctx context.Context, tokenHash []byte, expected model.Credentials, change model.CredentialChange,
	clock func() time.Time, idle time.Duration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin credential change: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := clock().UTC().Truncate(time.Millisecond)
	current, session, err := sessionCredentials(ctx, tx, tokenHash, "full", now, idle)
	if err != nil {
		return err
	}
	if !sameCredentials(current, expected) {
		return model.ErrNotSignedIn
	}
	userID := current.User.ID
	if change.PasswordHash == "" {
		if _, err = tx.ExecContext(ctx, "UPDATE users SET username=?,updated_at=? WHERE id=?", change.Username, now.UnixMilli(), userID); err != nil {
			return usernameError("change username", err)
		}
	} else {
		if _, err = tx.ExecContext(ctx, "UPDATE users SET password_hash=?,updated_at=?,generation=generation+1 WHERE id=?",
			change.PasswordHash, now.UnixMilli(), userID); err != nil {
			return fmt.Errorf("change password: %w", err)
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=? AND id<>?", userID, session.ID); err != nil {
			return fmt.Errorf("revoke other sessions after password change: %w", err)
		}
		if _, err = tx.ExecContext(ctx, "UPDATE sessions SET token_hash=?,auth_time=? WHERE id=?", change.NewTokenHash, now.UnixMilli(), session.ID); err != nil {
			return fmt.Errorf("rotate session token: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit credential change: %w", err)
	}
	return nil
}
