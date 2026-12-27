// Package authcmd wires the identity server and its listeners.
package authcmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"go.xchunk.org/vela/internal/auth/account"
	"go.xchunk.org/vela/internal/auth/adminsock"
	"go.xchunk.org/vela/internal/auth/store"
)

// Run serves the local administration listener until the context ends.
func Run(ctx context.Context) error {
	socket := os.Getenv("VELA_AUTH_SOCKET")
	if socket == "" {
		return errors.New("VELA_AUTH_SOCKET is required")
	}
	db, err := store.Open(ctx, os.Getenv("VELA_AUTH_DB"))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	listener, err := adminsock.ListenAdmin(socket)
	if err != nil {
		return err
	}
	defer func() { _ = listener.Close() }()
	server := &http.Server{Handler: adminsock.Handler(account.New(db, time.Now)), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 20 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		return fmt.Errorf("serve admin socket: %w", err)
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			return fmt.Errorf("stop admin server: %w", err)
		}
		return nil
	}
}
