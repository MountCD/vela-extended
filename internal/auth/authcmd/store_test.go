package authcmd

import (
	"errors"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"go.xchunk.org/vela/internal/auth/account"
	"go.xchunk.org/vela/internal/auth/adminclient"
	"go.xchunk.org/vela/internal/auth/adminsock"
	"go.xchunk.org/vela/internal/auth/model"
	"go.xchunk.org/vela/internal/auth/store"
)

func TestAccountLifecycle(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, err := store.Open(ctx, filepath.Join(dir, "db", "auth.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	now := time.Now()
	accounts := account.New(db, func() time.Time { return now })
	socket := filepath.Join(dir, "private", "admin.sock")
	l, err := adminsock.ListenAdmin(socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: adminsock.Handler(accounts), ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(l) }()
	defer func() { _ = srv.Close() }()
	created, err := adminclient.Admin(ctx, socket, "create", "alice")
	if err != nil || created.User == nil || created.TemporaryPassword == "" {
		t.Fatal("create failed", err)
	}
	info, err := adminclient.Admin(ctx, socket, "info", "ALICE")
	if err != nil || info.User == nil || info.User.ID != created.User.ID || info.TemporaryPassword != "" {
		t.Fatal("lookup failed", err)
	}
	_, token, err := accounts.Login(ctx, "alice", created.TemporaryPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = accounts.Session(ctx, token); !errors.Is(err, model.ErrInvalidCredentials) {
		t.Fatal("temporary session authorized")
	}
	reset, err := adminclient.Admin(ctx, socket, "reset-password", "alice")
	if err != nil || reset.TemporaryPassword == "" {
		t.Fatal("reset failed", err)
	}
	if _, _, err = accounts.Login(ctx, "alice", created.TemporaryPassword); !errors.Is(err, model.ErrInvalidCredentials) {
		t.Fatal("old password accepted")
	}
	now = now.Add(24 * time.Hour)
	if _, _, err = accounts.Login(ctx, "alice", reset.TemporaryPassword); !errors.Is(err, model.ErrInvalidCredentials) {
		t.Fatal("expired password accepted")
	}
}

func TestActivation(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "db", "auth.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	accounts := account.New(db, time.Now)
	user, temp, err := accounts.Create(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := accounts.Login(ctx, "alice", temp)
	if err != nil {
		t.Fatal(err)
	}
	if err = accounts.Activate(ctx, token, "alice2", temp); err == nil {
		t.Fatal("temporary password reused")
	}
	const password = "a new password for testing"
	if err = accounts.Activate(ctx, token, "alice2", password); err != nil {
		t.Fatal(err)
	}
	if _, err = accounts.Session(ctx, token); !errors.Is(err, model.ErrInvalidCredentials) {
		t.Fatal("setup session still usable")
	}
	active, _, err := accounts.Login(ctx, "alice2", password)
	if err != nil || active.ID != user.ID || active.TemporaryExpiresAt != nil {
		t.Fatal("activation failed", err)
	}
}
