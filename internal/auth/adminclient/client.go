// Package adminclient calls the identity service over its private socket.
package adminclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// User is the public account metadata, excluding credentials.
type User struct {
	ID                 string     `json:"id"`
	Username           string     `json:"username"`
	Status             string     `json:"status"`
	CreatedAt          time.Time  `json:"created_at"`
	LastLoginAt        *time.Time `json:"last_login_at"`
	TemporaryExpiresAt *time.Time `json:"temporary_expires_at"`
	Sessions           int        `json:"sessions"`
}

// Error is a structured failure returned by Vela Auth.
type Error struct {
	Code string `json:"error"`
}

func (e *Error) Error() string { return "admin request failed: " + e.Code }

// AdminResult carries account metadata and a one-time credential for create or reset.
type AdminResult struct {
	Issuer            string `json:"issuer"`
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
		var failure Error
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&failure); err == nil {
			switch failure.Code {
			case "invalid_request", "invalid_username", "unknown_user", "username_taken", "internal":
				return AdminResult{}, &failure
			}
		}
		return AdminResult{}, fmt.Errorf("admin request failed: HTTP %d", resp.StatusCode)
	}
	var result AdminResult
	if err = json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return AdminResult{}, fmt.Errorf("decode admin response: %w", err)
	}
	return result, nil
}
