// Package auth owns Vela Auth accounts and sessions in a separate SQLite database.
package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Store holds the identity database. It is independent of the file store.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Open creates or opens a private identity database.
func Open(ctx context.Context, path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("missing identity database path")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve auth database: %w", err)
	}
	if err = os.MkdirAll(filepath.Dir(abs), 0700); err != nil {
		return nil, fmt.Errorf("create auth directory: %w", err)
	}
	f, err := os.OpenFile(abs, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open auth database: %w", err)
	}
	if err = f.Chmod(0600); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("protect auth database: %w", err)
	}
	if err = f.Close(); err != nil {
		return nil, fmt.Errorf("close auth database: %w", err)
	}
	u := url.URL{Scheme: "file", Path: abs, RawQuery: "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_txlock=immediate"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("open auth store: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err = initialize(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db, now: time.Now}, nil
}

func initialize(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin auth migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var version int
	if err = tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read auth schema version: %w", err)
	}
	if version == 0 {
		_, err = tx.ExecContext(ctx, `
 CREATE TABLE users (
 id TEXT PRIMARY KEY, username TEXT NOT NULL COLLATE NOCASE UNIQUE,
 password_hash BLOB NOT NULL, salt BLOB NOT NULL,
 disabled INTEGER NOT NULL DEFAULT 0 CHECK(disabled IN (0,1)),
 temporary_expires_at INTEGER, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL,
 last_login_at INTEGER, generation INTEGER NOT NULL DEFAULT 0
 ) STRICT;
 CREATE TABLE sessions (
 id_hash BLOB PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id),
 created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL
 ) STRICT;
 CREATE INDEX sessions_user ON sessions(user_id);
 CREATE INDEX sessions_expiry ON sessions(expires_at);
 PRAGMA user_version=1;`)
		if err != nil {
			return fmt.Errorf("initialize auth schema: %w", err)
		}
	} else if version != 1 {
		return fmt.Errorf("unsupported auth schema version %d", version)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit auth migration: %w", err)
	}
	return nil
}

// Close releases the database connection.
func (s *Store) Close() error { return s.db.Close() }
