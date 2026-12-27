package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"go.xchunk.org/vela/internal/auth/model"
)

const userColumns = "id, username, disabled, temporary_expires_at"

func scanUser(row interface{ Scan(...any) error }) (model.User, error) {
	var user model.User
	var expiry sql.NullInt64
	if err := row.Scan(&user.ID, &user.Username, &user.Disabled, &expiry); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.User{}, model.ErrUnknownUser
		}
		return model.User{}, fmt.Errorf("read user: %w", err)
	}
	if expiry.Valid {
		t := time.UnixMilli(expiry.Int64).UTC()
		user.TemporaryExpiresAt = &t
	}
	return user, nil
}

// Info looks up one account by its current login.
func (s *Store) Info(ctx context.Context, username string) (model.User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE username=?", username))
}

// List returns account metadata in login order.
func (s *Store) List(ctx context.Context) ([]model.User, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+userColumns+" FROM users ORDER BY username")
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer func() { _ = rows.Close() }()
	users := []model.User{}
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate users: %w", err)
	}
	return users, nil
}

// InsertUser persists a new account and its initial credentials.
func (s *Store) InsertUser(ctx context.Context, user model.User, hash, salt []byte, now time.Time) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO users(id,username,password_hash,salt,temporary_expires_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?)", user.ID, user.Username, hash, salt, user.TemporaryExpiresAt.UnixMilli(), now.UnixMilli(), now.UnixMilli())
	if err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

// Credentials reads the snapshot used to verify an account password.
func (s *Store) Credentials(ctx context.Context, username string) (model.Credentials, error) {
	var credential model.Credentials
	user := &credential.User
	var expiry sql.NullInt64
	err := s.db.QueryRowContext(ctx, "SELECT "+userColumns+",salt,password_hash,generation FROM users WHERE username=?", username).
		Scan(&user.ID, &user.Username, &user.Disabled, &expiry, &credential.Salt, &credential.Hash, &credential.Generation)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return model.Credentials{}, fmt.Errorf("verify account: %w", err)
	}
	if expiry.Valid {
		t := time.UnixMilli(expiry.Int64).UTC()
		user.TemporaryExpiresAt = &t
	}
	return credential, nil
}
