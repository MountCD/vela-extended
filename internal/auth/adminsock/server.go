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
	"time"

	"go.xchunk.org/vela/internal/auth/account"
)

type adminResult struct {
	User              *account.User  `json:"user,omitempty"`
	Users             []account.User `json:"users,omitempty"`
	TemporaryPassword string         `json:"temporary_password,omitempty"`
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
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("check socket directory: %w", err)
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("admin socket directory must be private")
	}
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", path)
	if err != nil {
		return nil, fmt.Errorf("listen for admin requests: %w", err)
	}
	if err = os.Chmod(path, 0600); err != nil {
		_ = listener.Close()
		return nil, fmt.Errorf("protect socket: %w", err)
	}
	return listener, nil
}

// Handler handles requests on the Unix listener only.
func Handler(accounts *account.Service) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /users/{operation}", func(w http.ResponseWriter, r *http.Request) { admin(accounts, w, r) })
	return mux
}

func admin(accounts *account.Service, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("Content-Type") != "application/json" || r.Host != "localhost" || r.Header.Get("Origin") != "" {
		http.Error(w, "invalid request", 400)
		return
	}
	var input adminRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		http.Error(w, "invalid request", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var result adminResult
	var user account.User
	var err error
	name := input.Username
	switch r.PathValue("operation") {
	case "create":
		user, result.TemporaryPassword, err = accounts.Create(ctx, name)
	case "list":
		result.Users, err = accounts.List(ctx)
	case "info":
		user, err = accounts.Info(ctx, name)
	case "enable", "disable":
		user, err = accounts.SetDisabled(ctx, name, r.PathValue("operation") == "disable")
	case "reset-password":
		user, result.TemporaryPassword, err = accounts.ResetPassword(ctx, name)
	case "revoke-sessions":
		user, err = accounts.RevokeSessions(ctx, name)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, account.ErrInvalidUsername) {
			status = http.StatusBadRequest
		}
		if errors.Is(err, account.ErrUnknownUser) {
			status = http.StatusNotFound
		}
		http.Error(w, http.StatusText(status), status)
		return
	}
	if user.ID != "" {
		result.User = &user
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}
