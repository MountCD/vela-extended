package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"go.xchunk.org/vela/internal/auth/model"
)

// GrantSession reads the active user and session for a completed authorization request.
func (s *Store) GrantSession(ctx context.Context, requestID string, now time.Time, idle time.Duration) (model.User, model.Session, error) {
	var user model.User
	row := s.db.QueryRowContext(ctx, `SELECT users.id,users.username,`+sessionColumns+`
 FROM auth_requests JOIN sessions ON sessions.id=auth_requests.session_id JOIN users ON users.id=sessions.user_id
 WHERE auth_requests.id=? AND sessions.kind='full' AND `+validSession,
		requestID, now.UnixMilli(), now.Add(-idle).UnixMilli(), now.UnixMilli())
	session, err := scanSession(row, &user.ID, &user.Username)
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, model.Session{}, model.ErrExpiredRequest
	}
	if err != nil {
		return model.User{}, model.Session{}, fmt.Errorf("read authorization session: %w", err)
	}
	return user, session, nil
}

// ResolveAccessToken checks the token subject and session, then refreshes activity when due.
func (s *Store) ResolveAccessToken(ctx context.Context, tokenID, subject string, clock func() time.Time, idle time.Duration) (model.User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.User{}, fmt.Errorf("begin token lookup: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := clock()
	var user model.User
	row := tx.QueryRowContext(ctx, `SELECT users.id,users.username,`+sessionColumns+`
 FROM access_tokens JOIN sessions ON sessions.id=access_tokens.session_id JOIN users ON users.id=sessions.user_id
 WHERE access_tokens.id=? AND users.id=? AND access_tokens.expires_at>? AND sessions.kind='full' AND `+validSession,
		tokenID, subject, now.UnixMilli(), now.UnixMilli(), now.Add(-idle).UnixMilli(), now.UnixMilli())
	session, err := scanSession(row, &user.ID, &user.Username)
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, model.ErrExpiredRequest
	}
	if err != nil {
		return model.User{}, fmt.Errorf("read access-token session: %w", err)
	}
	if now.Sub(session.LastSeenAt) >= time.Hour {
		if _, err = tx.ExecContext(ctx, `UPDATE sessions SET last_seen_at=? WHERE id=?`, now.UnixMilli(), session.ID); err != nil {
			return model.User{}, fmt.Errorf("refresh access-token session: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return model.User{}, fmt.Errorf("commit access-token lookup: %w", err)
	}
	return user, nil
}

// RevokeAccessToken removes its session, cascading to associated tokens.
func (s *Store) RevokeAccessToken(ctx context.Context, tokenID, subject string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=? AND id=(SELECT session_id FROM access_tokens WHERE id=?)`, subject, tokenID)
	if err != nil {
		return false, fmt.Errorf("revoke access-token session: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count revoked access-token sessions: %w", err)
	}
	return n != 0, nil
}
