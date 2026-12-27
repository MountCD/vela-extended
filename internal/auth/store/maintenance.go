package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

// Ping checks that the identity database can answer a query.
func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

// Snapshot makes a private backup without overwriting an existing destination.
func (s *Store) Snapshot(ctx context.Context, dst string) error {
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600) // #nosec G304 -- operator-chosen backup path
	if err != nil {
		return fmt.Errorf("create auth snapshot: %w", err)
	}
	if err := errors.Join(f.Chmod(0600), f.Close()); err != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("protect auth snapshot: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", dst); err != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("snapshot auth database: %w", err)
	}
	return nil
}

// Cleanup removes expired sessions and tokens and old authorization requests.
func (s *Store) Cleanup(ctx context.Context, now time.Time, idle time.Duration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin auth cleanup: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at<=? OR (kind='full' AND last_seen_at<?)",
		now.UnixMilli(), now.Add(-idle).UnixMilli()); err != nil {
		return fmt.Errorf("clean up sessions: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM access_tokens WHERE expires_at<=?", now.UnixMilli()); err != nil {
		return fmt.Errorf("clean up access tokens: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM auth_requests WHERE expires_at<=?", now.Add(-time.Hour).UnixMilli()); err != nil {
		return fmt.Errorf("clean up authorization requests: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit auth cleanup: %w", err)
	}
	return nil
}
