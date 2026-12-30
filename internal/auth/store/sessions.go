package store

import (
	"context"
	"database/sql"
	"errors"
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
	result, err := tx.ExecContext(ctx, `UPDATE users SET last_login_at=?,password_hash=coalesce(nullif(?,''),password_hash)
 WHERE id=? AND username=? COLLATE BINARY AND generation=? AND disabled=0
 AND (temporary_expires_at IS NULL OR temporary_expires_at>?)`, now, session.RehashedPassword, session.UserID, session.Username, session.Generation, now)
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
	if err = insertSession(ctx, tx, session.Session, session.TokenHash); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit login: %w", err)
	}
	return nil
}

func insertSession(ctx context.Context, tx *sql.Tx, session model.Session, tokenHash []byte) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO sessions
  (id,token_hash,user_id,kind,amr,user_agent,auth_time,created_at,last_seen_at,expires_at)
  VALUES(?,?,?,?,?,?,?,?,?,?)`, session.ID, tokenHash, session.UserID, session.Kind, session.AMR, session.UserAgent,
		session.AuthTime.UnixMilli(), session.CreatedAt.UnixMilli(), session.LastSeenAt.UnixMilli(), session.ExpiresAt.UnixMilli())
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

const sessionColumns = `sessions.id,sessions.user_id,sessions.kind,sessions.amr,sessions.user_agent,
 sessions.auth_time,sessions.created_at,sessions.last_seen_at,sessions.expires_at`
const validSession = `sessions.expires_at>? AND users.disabled=0 AND
 ((sessions.kind='full' AND users.temporary_expires_at IS NULL AND sessions.last_seen_at>=?)
 OR (sessions.kind='setup' AND users.temporary_expires_at>?))`

func scanSession(row interface{ Scan(...any) error }, prefix ...any) (model.Session, error) {
	var session model.Session
	var auth, created, seen, expiry int64
	err := row.Scan(append(prefix, &session.ID, &session.UserID, &session.Kind, &session.AMR, &session.UserAgent,
		&auth, &created, &seen, &expiry)...)
	if err != nil {
		return model.Session{}, err
	}
	session.AuthTime = time.UnixMilli(auth).UTC()
	session.CreatedAt = time.UnixMilli(created).UTC()
	session.LastSeenAt = time.UnixMilli(seen).UTC()
	session.ExpiresAt = time.UnixMilli(expiry).UTC()
	return session, nil
}

func sessionCredentials(ctx context.Context, tx *sql.Tx, tokenHash []byte, kind string, now time.Time, idle time.Duration) (model.Credentials, model.Session, error) {
	var credentials model.Credentials
	var temporaryExpiry sql.NullInt64
	user := &credentials.User
	row := tx.QueryRowContext(ctx, `SELECT users.id,users.username,users.disabled,users.temporary_expires_at,
 users.password_hash,users.generation,`+sessionColumns+` FROM sessions JOIN users ON users.id=sessions.user_id
 WHERE sessions.token_hash=? AND sessions.kind=? AND `+validSession,
		tokenHash, kind, now.UnixMilli(), now.Add(-idle).UnixMilli(), now.UnixMilli())
	session, err := scanSession(row, &user.ID, &user.Username, &user.Disabled, &temporaryExpiry,
		&credentials.PasswordHash, &credentials.Generation)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Credentials{}, model.Session{}, model.ErrNotSignedIn
	}
	if err != nil {
		return model.Credentials{}, model.Session{}, fmt.Errorf("resolve session: %w", err)
	}
	if temporaryExpiry.Valid {
		at := time.UnixMilli(temporaryExpiry.Int64).UTC()
		user.TemporaryExpiresAt = &at
	}
	return credentials, session, nil
}

// SessionCredentials resolves the requested session kind and optionally touches its activity.
func (s *Store) SessionCredentials(ctx context.Context, tokenHash []byte, kind string, clock func() time.Time, idle time.Duration, touch bool) (model.Credentials, model.Session, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.Credentials{}, model.Session{}, fmt.Errorf("begin session resolution: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := clock().UTC().Truncate(time.Millisecond)
	credentials, session, err := sessionCredentials(ctx, tx, tokenHash, kind, now, idle)
	if err != nil {
		return model.Credentials{}, model.Session{}, err
	}
	if touch && now.Sub(session.LastSeenAt) >= time.Hour {
		if _, err = tx.ExecContext(ctx, "UPDATE sessions SET last_seen_at=? WHERE id=?", now.UnixMilli(), session.ID); err != nil {
			return model.Credentials{}, model.Session{}, fmt.Errorf("touch session: %w", err)
		}
		session.LastSeenAt = now
	}
	if err = tx.Commit(); err != nil {
		return model.Credentials{}, model.Session{}, fmt.Errorf("commit session resolution: %w", err)
	}
	return credentials, session, nil
}

// ListSessions lists live full sessions belonging to the account.
func (s *Store) ListSessions(ctx context.Context, userID string, now time.Time, idle time.Duration) ([]model.Session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+sessionColumns+` FROM sessions JOIN users ON users.id=sessions.user_id
 WHERE sessions.user_id=? AND sessions.kind='full' AND `+validSession+` ORDER BY sessions.created_at DESC,sessions.id DESC`,
		userID, now.UnixMilli(), now.Add(-idle).UnixMilli(), now.UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	sessions := []model.Session{}
	for rows.Next() {
		session, err := scanSession(rows)
		if err != nil {
			return nil, fmt.Errorf("read session: %w", err)
		}
		sessions = append(sessions, session)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sessions: %w", err)
	}
	return sessions, nil
}

// RevokeSession removes a session belonging to the specified user.
func (s *Store) RevokeSession(ctx context.Context, userID, sessionID string) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=? AND id=?", userID, sessionID); err != nil {
		return fmt.Errorf("revoke owned session: %w", err)
	}
	return nil
}

// RevokeOthers preserves the current session and revokes other sessions.
func (s *Store) RevokeOthers(ctx context.Context, userID, keepSessionID string, clock func() time.Time, idle time.Duration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin session revocation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := clock()
	var current int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM sessions JOIN users ON users.id=sessions.user_id
 WHERE sessions.user_id=? AND sessions.id=? AND sessions.kind='full' AND `+validSession,
		userID, keepSessionID, now.UnixMilli(), now.Add(-idle).UnixMilli(), now.UnixMilli()).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return model.ErrNotSignedIn
	}
	if err != nil {
		return fmt.Errorf("check retained session: %w", err)
	}
	if err = revokeOtherSessions(ctx, tx, userID, keepSessionID); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit session revocation: %w", err)
	}
	return nil
}

func revokeOtherSessions(ctx context.Context, tx *sql.Tx, userID, keepSessionID string) error {
	// In-flight sign-ins were verified before this revocation.
	if _, err := tx.ExecContext(ctx, "UPDATE users SET generation=generation+1 WHERE id=?", userID); err != nil {
		return fmt.Errorf("advance revocation generation: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=? AND id<>?", userID, keepSessionID); err != nil {
		return fmt.Errorf("revoke other sessions: %w", err)
	}
	return nil
}

// RevokeBrowserSessions verifies the caller's full session and revokes its
// target in the same transaction. A stale cookie cannot authorize the write.
func (s *Store) RevokeBrowserSessions(ctx context.Context, tokenHash []byte, targetID string, clock func() time.Time, idle time.Duration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin browser revocation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := clock()
	_, session, err := sessionCredentials(ctx, tx, tokenHash, "full", now, idle)
	if err != nil {
		return err
	}
	if targetID == "" {
		if err = revokeOtherSessions(ctx, tx, session.UserID, session.ID); err != nil {
			return err
		}
	} else {
		result, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id IN (
    SELECT sessions.id FROM sessions JOIN users ON users.id=sessions.user_id
    WHERE sessions.user_id=? AND sessions.id=? AND sessions.id<>? AND sessions.kind='full' AND `+validSession+`)`,
			session.UserID, targetID, session.ID, now.UnixMilli(), now.Add(-idle).UnixMilli(), now.UnixMilli())
		if err != nil {
			return fmt.Errorf("revoke selected browser session: %w", err)
		}
		count, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("count revoked browser sessions: %w", err)
		}
		if count == 0 {
			return model.ErrUnknownSession
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit browser revocation: %w", err)
	}
	return nil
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
