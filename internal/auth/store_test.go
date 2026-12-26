package auth

import (
	"errors"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

func TestAccountLifecycle(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := Open(ctx, filepath.Join(dir, "auth.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	now := time.Now()
	store.now = func() time.Time { return now }
	socket := filepath.Join(dir, "private", "admin.sock")
	l, err := ListenAdmin(socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: store.AdminHandler(), ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(l) }()
	defer func() { _ = srv.Close() }()
	created, err := Admin(ctx, socket, "create", "alice")
	if err != nil || created.User == nil || created.TemporaryPassword == "" {
		t.Fatal("create failed", err)
	}
	info, err := Admin(ctx, socket, "info", "ALICE")
	if err != nil || info.User == nil || info.User.ID != created.User.ID || info.TemporaryPassword != "" {
		t.Fatal("lookup failed", err)
	}
	_, token, err := store.Login(ctx, "alice", created.TemporaryPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Session(ctx, token); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("temporary session authorized")
	}
	reset, err := Admin(ctx, socket, "reset-password", "alice")
	if err != nil || reset.TemporaryPassword == "" {
		t.Fatal("reset failed", err)
	}
	if _, _, err = store.Login(ctx, "alice", created.TemporaryPassword); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("old password accepted")
	}
	now = now.Add(24 * time.Hour)
	if _, _, err = store.Login(ctx, "alice", reset.TemporaryPassword); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("expired password accepted")
	}
}

func TestActivation(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "auth.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	user, temp, err := store.Create(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := store.Login(ctx, "alice", temp)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Activate(ctx, token, "alice2", temp); err == nil {
		t.Fatal("temporary password reused")
	}
	const password = "a new password for testing"
	if err = store.Activate(ctx, token, "alice2", password); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Session(ctx, token); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("setup session still usable")
	}
	active, _, err := store.Login(ctx, "alice2", password)
	if err != nil || active.ID != user.ID || active.TemporaryExpiresAt != nil {
		t.Fatal("activation failed", err)
	}
}
