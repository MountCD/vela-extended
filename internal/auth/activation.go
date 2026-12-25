package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"unicode/utf8"
)

// Activate consumes a temporary session and replaces the password and optional
// login in one transaction. A successful setup requires a fresh login.
func (s *Store) Activate(ctx context.Context, token, username, password string) error {
	if username != "" && !validUsername.MatchString(username) {
		return ErrInvalidUsername
	}
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 15 || len(password) > 1024 {
		return errors.New("password must contain at least 15 characters and at most 1024 bytes")
	}
	var id string
	var oldHash, oldSalt []byte
	err := s.db.QueryRowContext(ctx, `SELECT users.id,password_hash,salt FROM users JOIN sessions ON users.id=sessions.user_id
 WHERE id_hash=? AND expires_at>? AND temporary_expires_at>? AND disabled=0`, sessionHash(token), s.now().UnixMilli(), s.now().UnixMilli()).Scan(&id, &oldHash, &oldSalt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalidCredentials
	}
	if err != nil {
		return fmt.Errorf("read activation session: %w", err)
	}
	if subtle.ConstantTimeCompare(hashPassword(password, oldSalt), oldHash) == 1 {
		return errors.New("choose a different password")
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	hash := hashPassword(password, salt)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin activation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := s.now().UnixMilli()
	result, err := tx.ExecContext(ctx, `UPDATE users SET username=coalesce(nullif(?,''),username),password_hash=?,salt=?,
 temporary_expires_at=NULL,updated_at=?,generation=generation+1 WHERE id=? AND disabled=0 AND temporary_expires_at>?
 AND EXISTS (SELECT 1 FROM sessions WHERE user_id=users.id AND id_hash=? AND expires_at>?)`, username, hash, salt, now, id, now, sessionHash(token), now)
	if err != nil {
		return fmt.Errorf("activate user: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check activation: %w", err)
	}
	if count != 1 {
		return ErrInvalidCredentials
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", id); err != nil {
		return fmt.Errorf("revoke setup sessions: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit activation: %w", err)
	}
	return nil
}
