// Package adminsock serves the local identity administration socket.
package adminsock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"go.xchunk.org/vela/internal/auth/account"
)

type userDTO struct {
	ID                 string     `json:"id"`
	Username           string     `json:"username"`
	Status             string     `json:"status"`
	CreatedAt          time.Time  `json:"created_at"`
	LastLoginAt        *time.Time `json:"last_login_at"`
	TemporaryExpiresAt *time.Time `json:"temporary_expires_at"`
	Sessions           int        `json:"sessions"`
}
type adminResult struct {
	Issuer            string     `json:"issuer"`
	User              *userDTO   `json:"user,omitempty"`
	Users             *[]userDTO `json:"users,omitempty"`
	TemporaryPassword string     `json:"temporary_password,omitempty"`
}

func toDTO(user account.User, count int) userDTO {
	status := "active"
	if user.Disabled {
		status = "disabled"
	} else if user.TemporaryExpiresAt != nil {
		status = "pending"
	}
	return userDTO{ID: user.ID, Username: user.Username, Status: status, CreatedAt: user.CreatedAt.UTC(), LastLoginAt: user.LastLoginAt, TemporaryExpiresAt: user.TemporaryExpiresAt, Sessions: count}
}

type adminRequest struct {
	Username string `json:"username"`
}

// ListenAdmin binds only in a private directory. Never unlink another server's socket.
func ListenAdmin(path string) (net.Listener, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create socket directory: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, fmt.Errorf("check socket directory: %w", err)
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 {
		return nil, errors.New("admin socket directory must be private")
	}
	unlock, err := lockSocket(path)
	if err != nil {
		return nil, err
	}
	keepLock := false
	defer func() {
		if !keepLock {
			_ = unlock()
		}
	}()
	if before, err := os.Lstat(path); err == nil {
		if before.Mode()&os.ModeSocket == 0 {
			return nil, errors.New("admin socket path is occupied")
		}
		conn, dialErr := (&net.Dialer{Timeout: time.Second}).DialContext(context.Background(), "unix", path)
		if dialErr == nil {
			_ = conn.Close()
			return nil, errors.New("admin socket is already in use")
		}
		if !errors.Is(dialErr, syscall.ECONNREFUSED) {
			return nil, fmt.Errorf("check existing socket: %w", dialErr)
		}
		after, err := os.Lstat(path)
		if err != nil || !os.SameFile(before, after) {
			return nil, errors.New("admin socket changed during startup")
		}
		if err = os.Remove(path); err != nil {
			return nil, fmt.Errorf("remove stale socket: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect socket path: %w", err)
	}
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", path)
	if err != nil {
		return nil, fmt.Errorf("listen for admin requests: %w", err)
	}
	if err = os.Chmod(path, 0600); err != nil {
		_ = listener.Close()
		return nil, fmt.Errorf("protect socket: %w", err)
	}
	keepLock = true
	return &lockedListener{Listener: listener, unlock: unlock}, nil
}

type lockedListener struct {
	net.Listener
	unlock func() error
	once   sync.Once
	err    error
}

func (l *lockedListener) Close() error {
	l.once.Do(func() { l.err = errors.Join(l.Listener.Close(), l.unlock()) })
	return l.err
}

// Handler handles requests on the Unix listener only.
func Handler(accounts *account.Service, issuer string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /users/{operation}", func(w http.ResponseWriter, r *http.Request) { admin(accounts, issuer, w, r) })
	return mux
}

func admin(accounts *account.Service, issuer string, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("Content-Type") != "application/json" || r.Host != "localhost" || r.Header.Get("Origin") != "" {
		writeError(w, 400, "invalid_request")
		return
	}
	var input *adminRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input == nil || decoder.Decode(&struct{}{}) != io.EOF {
		writeError(w, 400, "invalid_request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	result := adminResult{Issuer: issuer}
	var user account.User
	var err error
	name := input.Username
	operation := r.PathValue("operation")
	if operation != "list" && account.ValidateUsername(name) != nil {
		writeError(w, 400, "invalid_username")
		return
	}
	switch operation {
	case "create":
		user, result.TemporaryPassword, err = accounts.Create(ctx, name)
	case "list":
		var users []account.User
		users, err = accounts.List(ctx)
		if err == nil {
			list := make([]userDTO, 0, len(users))
			for _, u := range users {
				var sessions []account.Session
				sessions, err = accounts.Sessions(ctx, u.ID)
				if err != nil {
					break
				}
				list = append(list, toDTO(u, len(sessions)))
			}
			result.Users = &list
		}
	case "info":
		user, err = accounts.Info(ctx, name)
	case "enable", "disable":
		user, err = accounts.SetDisabled(ctx, name, r.PathValue("operation") == "disable")
	case "reset-password":
		user, result.TemporaryPassword, err = accounts.ResetPassword(ctx, name)
	case "revoke-sessions":
		user, err = accounts.RevokeAll(ctx, name)
	default:
		http.NotFound(w, r)
		return
	}
	count := 0
	if err == nil && operation == "info" {
		var sessions []account.Session
		sessions, err = accounts.Sessions(ctx, user.ID)
		count = len(sessions)
	}
	if err != nil {
		switch {
		case errors.Is(err, account.ErrInvalidUsername):
			writeError(w, 400, "invalid_username")
		case errors.Is(err, account.ErrUnknownUser):
			writeError(w, 404, "unknown_user")
		case errors.Is(err, account.ErrUsernameTaken):
			writeError(w, 409, "username_taken")
		default:
			writeError(w, 500, "internal")
		}
		return
	}
	if user.ID != "" {
		dto := toDTO(user, count)
		result.User = &dto
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func writeError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}
