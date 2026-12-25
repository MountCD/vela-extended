package auth

import (
	"bytes"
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
)

// AdminResult carries account metadata and a one-time credential for create or reset.
type AdminResult struct {
	User              *User  `json:"user,omitempty"`
	Users             []User `json:"users,omitempty"`
	TemporaryPassword string `json:"temporary_password,omitempty"`
}

type adminRequest struct {
	Username string `json:"username"`
}

// Admin calls the local identity service over its private socket.
func Admin(ctx context.Context, socket, operation, username string) (AdminResult, error) {
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}, DisableKeepAlives: true}
	body, err := json.Marshal(adminRequest{Username: username})
	if err != nil {
		return AdminResult{}, fmt.Errorf("encode admin request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/users/"+operation, bytes.NewReader(body))
	if err != nil {
		return AdminResult{}, fmt.Errorf("build admin request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return AdminResult{}, fmt.Errorf("connect to Vela Auth: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return AdminResult{}, fmt.Errorf("admin request failed: %s", resp.Status)
	}
	var result AdminResult
	if err = json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return AdminResult{}, fmt.Errorf("decode admin response: %w", err)
	}
	return result, nil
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

// AdminHandler is for the Unix listener only.
func (s *Store) AdminHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /users/{operation}", s.admin)
	return mux
}

func (s *Store) admin(w http.ResponseWriter, r *http.Request) {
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
	var result AdminResult
	var user User
	var err error
	name := input.Username
	switch r.PathValue("operation") {
	case "create":
		user, result.TemporaryPassword, err = s.Create(ctx, name)
	case "list":
		result.Users, err = s.List(ctx)
	case "info":
		user, err = s.Info(ctx, name)
	case "enable", "disable":
		user, err = s.SetDisabled(ctx, name, r.PathValue("operation") == "disable")
	case "reset-password":
		user, result.TemporaryPassword, err = s.ResetPassword(ctx, name)
	case "revoke-sessions":
		user, err = s.RevokeSessions(ctx, name)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrInvalidUsername) {
			status = http.StatusBadRequest
		}
		if errors.Is(err, ErrUnknownUser) {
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
