package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"go.xchunk.org/vela/internal/auth/model"
)

// CreateAuthRequest inserts an authorization request.
func (s *Store) CreateAuthRequest(ctx context.Context, request model.AuthRequest) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO auth_requests
		(id,binding_hash,client_id,redirect_uri,scopes,state,nonce,code_challenge,force_login,
		 session_id,code_hash,code_expires_at,code_used_at,created_at,expires_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		request.ID, request.BindingHash, request.ClientID, request.RedirectURI, request.Scopes, request.State,
		request.Nonce, request.CodeChallenge, request.ForceLogin, request.SessionID, request.CodeHash,
		request.CodeExpiresAt, request.CodeUsedAt, request.CreatedAt, request.ExpiresAt)
	if err != nil {
		return fmt.Errorf("insert authorization request: %w", err)
	}
	return nil
}

// AuthRequestByID reads an authorization request by its ID.
func (s *Store) AuthRequestByID(ctx context.Context, id string) (model.AuthRequest, error) {
	var request model.AuthRequest
	err := s.db.QueryRowContext(ctx, `SELECT id,binding_hash,client_id,redirect_uri,scopes,state,nonce,code_challenge,
		force_login,session_id,code_hash,code_expires_at,code_used_at,created_at,expires_at
		FROM auth_requests WHERE id=?`, id).Scan(
		&request.ID, &request.BindingHash, &request.ClientID, &request.RedirectURI, &request.Scopes, &request.State,
		&request.Nonce, &request.CodeChallenge, &request.ForceLogin, &request.SessionID, &request.CodeHash,
		&request.CodeExpiresAt, &request.CodeUsedAt, &request.CreatedAt, &request.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return model.AuthRequest{}, fmt.Errorf("%w: %w", model.ErrExpiredRequest, err)
	}
	if err != nil {
		return model.AuthRequest{}, fmt.Errorf("read authorization request: %w", err)
	}
	return request, nil
}

// CompleteAuthRequest consumes the pending state only for a live full session.
func (s *Store) CompleteAuthRequest(ctx context.Context, id, sessionID string, clock func() time.Time, idle time.Duration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin authorization completion: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := clock()
	result, err := tx.ExecContext(ctx, `UPDATE auth_requests SET session_id=?
 WHERE id=? AND session_id IS NULL AND code_used_at IS NULL AND expires_at>?
 AND EXISTS (SELECT 1 FROM sessions JOIN users ON users.id=sessions.user_id
 WHERE sessions.id=? AND sessions.kind='full' AND `+validSession+`)`,
		sessionID, id, now.UnixMilli(), sessionID, now.UnixMilli(), now.Add(-idle).UnixMilli(), now.UnixMilli())
	if err != nil {
		return fmt.Errorf("complete authorization request: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("count completed authorization requests: %w", err)
	}
	if n != 1 {
		return model.ErrExpiredRequest
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit authorization completion: %w", err)
	}
	return nil
}

// CreateAccessToken inserts an access token for an existing session.
func (s *Store) CreateAccessToken(ctx context.Context, token model.AccessToken) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO access_tokens(id,session_id,auth_request_id,created_at,expires_at) VALUES(?,?,?,?,?)",
		token.ID, token.SessionID, token.AuthRequestID, token.CreatedAt, token.ExpiresAt)
	if err != nil {
		return fmt.Errorf("insert access token: %w", err)
	}
	return nil
}

// AccessTokenByID reads a stored access token.
func (s *Store) AccessTokenByID(ctx context.Context, id string) (model.AccessToken, error) {
	var token model.AccessToken
	err := s.db.QueryRowContext(ctx, "SELECT id,session_id,auth_request_id,created_at,expires_at FROM access_tokens WHERE id=?", id).
		Scan(&token.ID, &token.SessionID, &token.AuthRequestID, &token.CreatedAt, &token.ExpiresAt)
	if err != nil {
		return model.AccessToken{}, fmt.Errorf("read access token: %w", err)
	}
	return token, nil
}

// CreateSigningKey inserts private key material into the auth database.
func (s *Store) CreateSigningKey(ctx context.Context, key model.SigningKey) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO signing_keys(id,pkcs8,created_at,retired_at) VALUES(?,?,?,?)",
		key.ID, key.PKCS8, key.CreatedAt, key.RetiredAt)
	if err != nil {
		return fmt.Errorf("insert signing key: %w", err)
	}
	return nil
}

// SigningKeys lists keys in creation order, including retired keys.
func (s *Store) SigningKeys(ctx context.Context) ([]model.SigningKey, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,pkcs8,created_at,retired_at FROM signing_keys ORDER BY created_at,id")
	if err != nil {
		return nil, fmt.Errorf("list signing keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var keys []model.SigningKey
	for rows.Next() {
		var key model.SigningKey
		if err := rows.Scan(&key.ID, &key.PKCS8, &key.CreatedAt, &key.RetiredAt); err != nil {
			return nil, fmt.Errorf("read signing key: %w", err)
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate signing keys: %w", err)
	}
	return keys, nil
}

// Setting reads a setting without interpreting its value.
func (s *Store) Setting(ctx context.Context, name string) ([]byte, error) {
	var value []byte
	if err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE name=?", name).Scan(&value); err != nil {
		return nil, fmt.Errorf("read auth setting: %w", err)
	}
	return value, nil
}

// SetSetting writes a setting without interpreting its value.
func (s *Store) SetSetting(ctx context.Context, name string, value []byte) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(name,value) VALUES(?,?)
		ON CONFLICT(name) DO UPDATE SET value=excluded.value`, name, value)
	if err != nil {
		return fmt.Errorf("write auth setting: %w", err)
	}
	return nil
}
