package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Backup snapshots an existing identity database without creating or migrating
// the source. VACUUM INTO can write the destination from a read-only connection.
func Backup(ctx context.Context, source, destination string) error {
	absolute, err := filepath.Abs(source)
	if err != nil {
		return fmt.Errorf("resolve auth backup source: %w", err)
	}
	db, err := openSQLite(absolute, "mode=ro")
	if err != nil {
		return fmt.Errorf("open auth backup source: %w", err)
	}
	defer func() { _ = db.Close() }()
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return fmt.Errorf("read auth migrations: %w", err)
	}
	version, err := schemaVersion(ctx, db, len(entries))
	if err != nil {
		return fmt.Errorf("check auth backup source: %w", err)
	}
	if version == 0 {
		return errors.New("auth backup source has no initialized schema")
	}
	return (&Store{db: db}).Snapshot(ctx, destination)
}

// Ping checks that the identity database can answer a query.
func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

// Snapshot makes a private backup without overwriting an existing destination.
func (s *Store) Snapshot(ctx context.Context, dst string) error {
	// SQLite interprets some relative names as URIs or special databases.
	absolute, err := filepath.Abs(dst)
	if err != nil {
		return fmt.Errorf("resolve auth snapshot path: %w", err)
	}
	f, err := os.OpenFile(absolute, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600) // #nosec G304 G703 -- operator-chosen backup path
	if err != nil {
		return fmt.Errorf("create auth snapshot: %w", err)
	}
	if err := errors.Join(f.Chmod(0600), f.Close()); err != nil {
		_ = os.Remove(absolute)
		return fmt.Errorf("protect auth snapshot: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", absolute); err != nil {
		_ = os.Remove(absolute)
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
