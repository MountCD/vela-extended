package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"go.xchunk.org/vela/internal/auth/model"
)

const liveGrantSession = `SELECT 1 FROM sessions JOIN users ON users.id=sessions.user_id
 WHERE sessions.id=auth_requests.session_id AND sessions.kind='full' AND ` + validSession

// SaveBoundCode stores a code hash for a pending callback with a live session.
func (s *Store) SaveBoundCode(ctx context.Context, id string, bindingHash, codeHash []byte, clock func() time.Time, idle time.Duration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin code creation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := clock()
	result, err := tx.ExecContext(ctx, `UPDATE auth_requests SET code_hash=?,code_expires_at=?
 WHERE id=? AND binding_hash=? AND code_hash IS NULL AND expires_at>? AND EXISTS (`+liveGrantSession+`)`,
		codeHash, now.Add(time.Minute).UnixMilli(), id, bindingHash, now.UnixMilli(), now.UnixMilli(), now.Add(-idle).UnixMilli(), now.UnixMilli())
	if err != nil {
		return fmt.Errorf("save authorization code: %w", err)
	}
	if err = requireGrantRow(result); err != nil {
		return err
	}
	return tx.Commit()
}

// ConsumeAuthCode records a single code use and revokes issuance for any repeated use.
func (s *Store) ConsumeAuthCode(ctx context.Context, codeHash []byte, clock func() time.Time, idle time.Duration) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin code consumption: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := clock()
	var id string
	var used sql.NullInt64
	var accountID string
	err = tx.QueryRowContext(ctx, `SELECT auth_requests.id,code_used_at,coalesce(sessions.user_id,'')
 FROM auth_requests LEFT JOIN sessions ON sessions.id=auth_requests.session_id WHERE code_hash=?`, codeHash).Scan(&id, &used, &accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", model.ErrExpiredRequest
	}
	if err != nil {
		return "", fmt.Errorf("read authorization code state: %w", err)
	}
	if used.Valid {
		if _, err = tx.ExecContext(ctx, `UPDATE auth_requests SET code_replayed_at=coalesce(code_replayed_at,?) WHERE id=?`, now.UnixMilli(), id); err != nil {
			return "", fmt.Errorf("record repeated code use: %w", err)
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM access_tokens WHERE auth_request_id=?`, id); err != nil {
			return "", fmt.Errorf("revoke tokens for repeated code use: %w", err)
		}
		if err = tx.Commit(); err != nil {
			return "", fmt.Errorf("commit code revocation: %w", err)
		}
		return "", model.ReusedCode{AccountID: accountID}
	}
	result, err := tx.ExecContext(ctx, `UPDATE auth_requests SET code_used_at=? WHERE id=? AND code_used_at IS NULL
 AND code_expires_at>? AND EXISTS (`+liveGrantSession+`)`,
		now.UnixMilli(), id, now.UnixMilli(), now.UnixMilli(), now.Add(-idle).UnixMilli(), now.UnixMilli())
	if err != nil {
		return "", fmt.Errorf("consume authorization code: %w", err)
	}
	if err = requireGrantRow(result); err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", fmt.Errorf("commit code use: %w", err)
	}
	return id, nil
}

// IssueAuthAccessToken creates a token only for a live, consumed and unreplayed grant.
func (s *Store) IssueAuthAccessToken(ctx context.Context, requestID, tokenID string, clock func() time.Time, idle time.Duration) (time.Time, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return time.Time{}, fmt.Errorf("begin token issuance: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := clock()
	var expiry int64
	err = tx.QueryRowContext(ctx, `INSERT INTO access_tokens(id,session_id,auth_request_id,created_at,expires_at)
 SELECT ?,sessions.id,auth_requests.id,?,sessions.expires_at
 FROM auth_requests JOIN sessions ON sessions.id=auth_requests.session_id JOIN users ON users.id=sessions.user_id
 WHERE auth_requests.id=? AND code_used_at IS NOT NULL AND code_replayed_at IS NULL AND sessions.kind='full'
 AND `+validSession+` RETURNING expires_at`,
		tokenID, now.UnixMilli(), requestID, now.UnixMilli(), now.Add(-idle).UnixMilli(), now.UnixMilli()).Scan(&expiry)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, model.ErrExpiredRequest
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("issue access token: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return time.Time{}, fmt.Errorf("commit token issuance: %w", err)
	}
	return time.UnixMilli(expiry).UTC(), nil
}

func requireGrantRow(result sql.Result) error {
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("count updated grant rows: %w", err)
	}
	if count != 1 {
		return model.ErrExpiredRequest
	}
	return nil
}
