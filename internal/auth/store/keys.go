package store

import (
	"context"
	"fmt"

	"go.xchunk.org/vela/internal/auth/model"
)

// PrepareProviderKeys persists the singleton encryption key and applies signing-key maintenance atomically.
func (s *Store) PrepareProviderKeys(ctx context.Context, replacement *model.SigningKey, secret []byte, now, rotateBefore, deleteThrough int64) ([]byte, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin provider key maintenance: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings(name,value) VALUES('crypto_key',?) ON CONFLICT(name) DO NOTHING`, secret); err != nil {
		return nil, fmt.Errorf("initialize provider encryption key: %w", err)
	}
	var persisted []byte
	if err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE name='crypto_key'`).Scan(&persisted); err != nil {
		return nil, fmt.Errorf("read provider encryption key: %w", err)
	}
	if replacement != nil {
		var fresh bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM signing_keys WHERE retired_at IS NULL AND created_at>=?)`, rotateBefore).Scan(&fresh)
		if err != nil {
			return nil, fmt.Errorf("check signing key age: %w", err)
		}
		if !fresh {
			if _, err = tx.ExecContext(ctx, `UPDATE signing_keys SET retired_at=? WHERE retired_at IS NULL`, now); err != nil {
				return nil, fmt.Errorf("retire provider signing key: %w", err)
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO signing_keys(id,pkcs8,created_at) VALUES(?,?,?)`, replacement.ID, replacement.PKCS8, replacement.CreatedAt); err != nil {
				return nil, fmt.Errorf("insert provider signing key: %w", err)
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM signing_keys WHERE retired_at<=?`, deleteThrough); err != nil {
		return nil, fmt.Errorf("prune provider signing keys: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit provider key maintenance: %w", err)
	}
	return persisted, nil
}
