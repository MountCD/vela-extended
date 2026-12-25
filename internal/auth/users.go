package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/oklog/ulid/v2"
	"golang.org/x/crypto/argon2"
)

// ErrInvalidCredentials is shared by all rejected authentication attempts.
var ErrInvalidCredentials = errors.New("invalid credentials")

// ErrInvalidUsername indicates an invalid account name.
var ErrInvalidUsername = errors.New("invalid username")

// ErrUnknownUser indicates an absent account in the local admin interface.
var ErrUnknownUser = errors.New("unknown user")

var validUsername = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// User is the public account metadata, excluding credentials.
type User struct {
	generation         int64
	ID                 string     `json:"id"`
	Username           string     `json:"username"`
	Disabled           bool       `json:"disabled"`
	TemporaryExpiresAt *time.Time `json:"temporary_expires_at,omitempty"`
}

const userColumns = "id, username, disabled, temporary_expires_at"

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var user User
	var expiry sql.NullInt64
	if err := row.Scan(&user.ID, &user.Username, &user.Disabled, &expiry); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrUnknownUser
		}
		return User{}, fmt.Errorf("read user: %w", err)
	}
	if expiry.Valid {
		t := time.UnixMilli(expiry.Int64).UTC()
		user.TemporaryExpiresAt = &t
	}
	return user, nil
}

// Info looks up one account by its current login.
func (s *Store) Info(ctx context.Context, username string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE username=?", username))
}

// List returns account metadata in login order.
func (s *Store) List(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+userColumns+" FROM users ORDER BY username")
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer func() { _ = rows.Close() }()
	users := []User{}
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

func randomToken() string {
	raw := make([]byte, 32)
	rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func hashPassword(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 3, 64*1024, 4, 32)
}

func temporaryPassword() (string, []byte, []byte) {
	password := randomToken()
	salt := make([]byte, 16)
	rand.Read(salt)
	return password, hashPassword(password, salt), salt
}

// Create generates a temporary password and returns it only after insertion.
func (s *Store) Create(ctx context.Context, username string) (User, string, error) {
	if !validUsername.MatchString(username) {
		return User{}, "", ErrInvalidUsername
	}
	password, hash, salt := temporaryPassword()
	now := s.now().UTC().Truncate(time.Millisecond)
	expiry := now.Add(24 * time.Hour)
	user := User{ID: ulid.Make().String(), Username: username, TemporaryExpiresAt: &expiry}
	_, err := s.db.ExecContext(ctx, "INSERT INTO users(id,username,password_hash,salt,temporary_expires_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?)", user.ID, username, hash, salt, expiry.UnixMilli(), now.UnixMilli(), now.UnixMilli())
	if err != nil {
		return User{}, "", fmt.Errorf("create user: %w", err)
	}
	return user, password, nil
}

func (s *Store) verifyPassword(ctx context.Context, username, password string) (User, error) {
	if len(password) > 1024 {
		return User{}, ErrInvalidCredentials
	}
	var user User
	var salt, hash []byte
	var expiry sql.NullInt64
	err := s.db.QueryRowContext(ctx, "SELECT "+userColumns+",salt,password_hash,generation FROM users WHERE username=?", username).Scan(&user.ID, &user.Username, &user.Disabled, &expiry, &salt, &hash, &user.generation)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return User{}, fmt.Errorf("verify account: %w", err)
	}
	// Run the same expensive check even for an unknown account.
	if len(salt) == 0 {
		salt = make([]byte, 16)
	}
	if subtle.ConstantTimeCompare(hashPassword(password, salt), hash) != 1 || user.Disabled || (expiry.Valid && s.now().UnixMilli() >= expiry.Int64) {
		return User{}, ErrInvalidCredentials
	}
	if expiry.Valid {
		t := time.UnixMilli(expiry.Int64).UTC()
		user.TemporaryExpiresAt = &t
	}
	return user, nil
}
