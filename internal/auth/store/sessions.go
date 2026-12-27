package store

import (
	"context"
	"fmt"
	"time"

	"go.xchunk.org/vela/internal/auth/model"
)

// StartSession records a login and inserts a session atomically. Build the
// session after opening the transaction so the expiry check uses current time.
func (s *Store) StartSession(ctx context.Context, build func() model.LoginWrite) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin login: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	session := build()
	now := session.CreatedAt.UnixMilli()
	// Recheck the generation after hashing outside the transaction.
	result, err := tx.ExecContext(ctx, "UPDATE users SET last_login_at=? WHERE id=? AND generation=? AND disabled=0 AND (temporary_expires_at IS NULL OR temporary_expires_at>?)", now, session.UserID, session.Generation, now)
	if err != nil {
		return fmt.Errorf("record login: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check login: %w", err)
	}
	if n != 1 {
		return model.ErrInvalidCredentials
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO sessions
        (id,token_hash,user_id,kind,amr,auth_time,created_at,last_seen_at,expires_at)
        VALUES(?,?,?,?,'pwd',?,?,?,?)`, session.ID, session.TokenHash, session.UserID, session.Kind, now, now, now, session.ExpiresAt.UnixMilli())
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit login: %w", err)
	}
	return nil
}

// ResolveSession looks up the active user of an unexpired session.
func (s *Store) ResolveSession(ctx context.Context, tokenHash []byte, now time.Time) (model.User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT users.id, users.username, users.disabled, users.temporary_expires_at
        FROM users JOIN sessions ON users.id=sessions.user_id
        WHERE token_hash=? AND kind='full' AND expires_at>? AND disabled=0 AND temporary_expires_at IS NULL`, tokenHash, now.UnixMilli()))
}

// DeleteSession removes a single session.
func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash=?", tokenHash)
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

// ChangeAccount changes a user and revokes their sessions in one transaction.
func (s *Store) ChangeAccount(ctx context.Context, username string, change model.AccountChange, now func() time.Time) (model.User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.User{}, fmt.Errorf("begin account change: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	fields := "generation=generation+1"
	var args []any
	if change.Disabled != nil {
		fields += ", disabled=?"
		args = append(args, *change.Disabled)
	}
	if password := change.Password; password != nil {
		fields += ", password_hash=?, temporary_expires_at=?"
		args = append(args, password.PasswordHash, password.ExpiresAt.UnixMilli())
	}
	args = append(args, now().UnixMilli(), username)
	user, err := scanUser(tx.QueryRowContext(ctx, "UPDATE users SET "+fields+",updated_at=? WHERE username=? RETURNING "+userColumns, args...))
	if err != nil {
		return model.User{}, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", user.ID); err != nil {
		return model.User{}, fmt.Errorf("revoke sessions: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return model.User{}, fmt.Errorf("commit account change: %w", err)
	}
	return user, nil
}
