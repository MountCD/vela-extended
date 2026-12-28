package authcmd

import (
	"errors"
	"net/http"
	"net/netip"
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
	srv := &http.Server{Handler: adminsock.Handler(accounts, authOrigin), ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(l) }()
	defer func() { _ = srv.Close() }()
	empty, err := adminclient.Admin(ctx, socket, "list", "")
	if err != nil || empty.Issuer != authOrigin || empty.Users == nil || len(empty.Users) != 0 {
		t.Fatal("empty account list did not round-trip", err)
	}
	created, err := adminclient.Admin(ctx, socket, "create", "alice")
	if err != nil || created.User == nil || created.TemporaryPassword == "" {
		t.Fatal("create failed", err)
	}
	for _, tc := range []struct{ operation, name, code string }{
		{"info", "missing", "unknown_user"}, {"create", "not valid", "invalid_username"}, {"create", "ALICE", "username_taken"},
	} {
		_, err := adminclient.Admin(ctx, socket, tc.operation, tc.name)
		var failure *adminclient.Error
		if !errors.As(err, &failure) || failure.Code != tc.code {
			t.Fatalf("%s: expected %s, got %v", tc.operation, tc.code, err)
		}
	}
	info, err := adminclient.Admin(ctx, socket, "info", "ALICE")
	if err != nil || info.User == nil || info.User.ID != created.User.ID || info.TemporaryPassword != "" || info.User.Status != "pending" || info.User.CreatedAt.IsZero() || info.User.Sessions != 0 {
		t.Fatal("lookup failed", err)
	}
	_, token, err := accounts.SignIn(ctx, account.SignInInput{Username: "alice", Password: created.TemporaryPassword, IP: netip.MustParseAddr("192.0.2.1")})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = accounts.Resolve(ctx, token); !errors.Is(err, model.ErrNotSignedIn) {
		t.Fatal("temporary session authorized")
	}
	reset, err := adminclient.Admin(ctx, socket, "reset-password", "alice")
	if err != nil || reset.TemporaryPassword == "" {
		t.Fatal("reset failed", err)
	}
	if _, _, err = accounts.SignIn(ctx, account.SignInInput{Username: "alice", Password: created.TemporaryPassword, IP: netip.MustParseAddr("192.0.2.1")}); !errors.Is(err, model.ErrInvalidCredentials) {
		t.Fatal("old password accepted")
	}
	now = now.Add(24 * time.Hour)
	if _, _, err = accounts.SignIn(ctx, account.SignInInput{Username: "alice", Password: reset.TemporaryPassword, IP: netip.MustParseAddr("192.0.2.1")}); !errors.Is(err, model.ErrInvalidCredentials) {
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
	_, token, err := accounts.SignIn(ctx, account.SignInInput{Username: "alice", Password: temp, IP: netip.MustParseAddr("192.0.2.1")})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = accounts.FinishSetup(ctx, token, account.SetupInput{Username: "alice2", Password: temp, ConfirmPassword: temp}); err == nil {
		t.Fatal("temporary password reused")
	}
	const password = "a new password for testing"
	_, fullToken, err := accounts.FinishSetup(ctx, token, account.SetupInput{Username: "alice2", Password: password, ConfirmPassword: password})
	if err != nil {
		t.Fatal(err)
	}
	if active, _, resolveErr := accounts.Resolve(ctx, fullToken); resolveErr != nil || active.ID != user.ID {
		t.Fatal("setup did not return a full session", resolveErr)
	}
	if _, _, err = accounts.ResolveSetup(ctx, token); !errors.Is(err, model.ErrNotSignedIn) {
		t.Fatal("setup session was not consumed", err)
	}
	if _, _, err = accounts.Resolve(ctx, token); !errors.Is(err, model.ErrNotSignedIn) {
		t.Fatal("setup session still usable")
	}
	active, _, err := accounts.SignIn(ctx, account.SignInInput{Username: "alice2", Password: password, IP: netip.MustParseAddr("192.0.2.1")})
	if err != nil || active.UserID != user.ID || active.Kind != "full" {
		t.Fatal("activation failed", err)
	}
}
