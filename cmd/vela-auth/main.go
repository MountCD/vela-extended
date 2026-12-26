// Command vela-auth serves Vela's independent identity database.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.xchunk.org/vela/internal/auth"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "vela-auth:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	socket := os.Getenv("VELA_AUTH_SOCKET")
	if socket == "" {
		return errors.New("VELA_AUTH_SOCKET is required")
	}
	store, err := auth.Open(ctx, os.Getenv("VELA_AUTH_DB"))
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	listener, err := auth.ListenAdmin(socket)
	if err != nil {
		return err
	}
	defer func() { _ = listener.Close() }()
	server := &http.Server{Handler: store.AdminHandler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 20 * time.Second}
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
