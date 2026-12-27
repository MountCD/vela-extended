// Package store owns Vela Auth accounts and sessions in a separate SQLite database.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Store holds the private identity database.
type Store struct {
	db *sql.DB
}

// Open creates or opens a private identity database and applies migrations.
func Open(ctx context.Context, path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("missing identity database path")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve auth database: %w", err)
	}
	directory := filepath.Dir(absolute)
	if err = os.MkdirAll(directory, 0700); err != nil { // #nosec G703 -- directory from the operator-configured database path
		return nil, fmt.Errorf("create auth directory: %w", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(directory) // #nosec G703 -- directory from the operator-configured database path
		if err != nil {
			return nil, fmt.Errorf("check auth directory: %w", err)
		}
		if info.Mode().Perm() != 0700 {
			return nil, errors.New("auth database directory must have mode 0700")
		}
	}
	file, err := os.OpenFile(absolute, os.O_CREATE|os.O_RDWR, 0600) // #nosec G304 G703 -- operator-configured auth database
	if err != nil {
		return nil, fmt.Errorf("open auth database: %w", err)
	}
	if err := errors.Join(file.Chmod(0600), file.Close()); err != nil {
		return nil, fmt.Errorf("protect auth database: %w", err)
	}
	db, err := openSQLite(absolute, "_pragma=journal_mode(WAL)&_txlock=immediate")
	if err != nil {
		return nil, fmt.Errorf("open auth store: %w", err)
	}
	if err := migrate(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func openSQLite(path, options string) (*sql.DB, error) {
	const pragmas = "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(FULL)"
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: pragmas + "&" + options}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return db, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		return fmt.Errorf("read auth migrations: %w", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin auth migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	version, err := schemaVersion(ctx, tx, len(entries))
	if err != nil {
		return err
	}
	for i, entry := range entries {
		number, _, ok := strings.Cut(entry.Name(), "_")
		next, err := strconv.Atoi(number)
		if !ok || err != nil || next != i+1 || !strings.HasSuffix(entry.Name(), ".sql") {
			return fmt.Errorf("invalid auth migration name %q", entry.Name())
		}
		if next <= version {
			continue
		}
		sqlText, err := migrations.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return fmt.Errorf("read auth migration %s: %w", entry.Name(), err)
		}
		if _, err := tx.ExecContext(ctx, string(sqlText)); err != nil {
			return fmt.Errorf("apply auth migration %s: %w", entry.Name(), err)
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version="+strconv.Itoa(next)); err != nil {
			return fmt.Errorf("write auth schema version: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit auth migration: %w", err)
	}
	return nil
}

func schemaVersion(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, latest int) (int, error) {
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("read auth schema version: %w", err)
	}
	if version > latest {
		return 0, fmt.Errorf("auth schema version %d is newer than this binary supports (%d)", version, latest)
	}
	if version == 1 {
		// The unreleased draft also used version 1. Keep its data intact and
		// require a new database instead of treating the draft as migrated.
		var columns int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info('sessions') WHERE name='token_hash'").Scan(&columns); err != nil {
			return 0, fmt.Errorf("check auth schema: %w", err)
		}
		if columns != 1 {
			return 0, errors.New("unreleased auth database schema: configure a new database file")
		}
	}
	return version, nil
}

// Close releases the database connection.
func (s *Store) Close() error { return s.db.Close() }
