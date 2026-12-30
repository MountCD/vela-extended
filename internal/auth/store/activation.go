package store

import (
	"context"
	"fmt"
	"time"

	"go.xchunk.org/vela/internal/auth/model"
)

// FinishSetup consumes the live setup session and replaces it with a full session.
func (s *Store) FinishSetup(ctx context.Context, tokenHash []byte, expected model.Credentials, username, passwordHash string, newTokenHash []byte,
	clock func() time.Time, build func(time.Time) model.Session) (model.Session, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.Session{}, fmt.Errorf("begin setup: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := clock().UTC().Truncate(time.Millisecond)
	current, _, err := sessionCredentials(ctx, tx, tokenHash, "setup", now, 0)
	if err != nil {
		return model.Session{}, err
	}
	if !sameCredentials(current, expected) {
		return model.Session{}, model.ErrNotSignedIn
	}
	if _, err = tx.ExecContext(ctx, `UPDATE users SET username=?,password_hash=?,
 temporary_expires_at=NULL,updated_at=?,generation=generation+1 WHERE id=?`,
		username, passwordHash, now.UnixMilli(), current.User.ID); err != nil {
		return model.Session{}, usernameError("finish setup", err)
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", current.User.ID); err != nil {
		return model.Session{}, fmt.Errorf("revoke setup sessions: %w", err)
	}
	session := build(now)
	if err = insertSession(ctx, tx, session, newTokenHash); err != nil {
		return model.Session{}, err
	}
	if err = tx.Commit(); err != nil {
		return model.Session{}, fmt.Errorf("commit setup: %w", err)
	}
	return session, nil
}

// Checked under the same immediate transaction as the write. A case-only
// rename leaves generation unchanged but invalidates a stale name snapshot.
func sameCredentials(current, expected model.Credentials) bool {
	return current.User.ID == expected.User.ID && current.User.Username == expected.User.Username &&
		current.Generation == expected.Generation
}
