package authcmd

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.xchunk.org/vela/internal/auth/account"
	"go.xchunk.org/vela/internal/auth/store"
)

func commandEnv(t *testing.T) map[string]string {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "secret")
	if err := os.WriteFile(path, []byte(strings.Repeat("s", 32)), 0600); err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"VELA_AUTH_ISSUER": "https://auth.example.com", "VELA_AUTH_CLIENT_URL": "https://store.example.com",
		"VELA_AUTH_CLIENT_SECRET_FILE": path, "VELA_AUTH_DB": filepath.Join(root, "db", "auth.sqlite"),
		"VELA_AUTH_SOCKET": filepath.Join(root, "socket", "admin.sock"),
	}
}

func TestBackupRequiresSourceAndPreservesAccount(t *testing.T) {
	env := commandEnv(t)
	lookup := func(name string) (string, bool) { value, ok := env[name]; return value, ok }
	out := filepath.Join(filepath.Dir(env["VELA_AUTH_DB"]), "backup.sqlite")
	run := func() error {
		return execute(t.Context(), []string{"backup", "--out", out}, lookup, io.Discard, io.Discard)
	}
	// Give the destination an existing directory so the command can only
	// fail because the source database is missing.
	if err := os.Mkdir(filepath.Dir(out), 0700); err != nil {
		t.Fatal(err)
	}
	if err := run(); err == nil {
		t.Fatal("backup accepted a missing source")
	}
	for _, path := range []string{env["VELA_AUTH_DB"], out} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("unexpected file at %s: %v", path, err)
		}
	}
	db, err := store.Open(t.Context(), env["VELA_AUTH_DB"])
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	created, _, err := account.New(db, time.Now).Create(t.Context(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("backup mode = %o", info.Mode().Perm())
	}
	restored, err := store.Open(t.Context(), out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = restored.Close() }()
	user, err := restored.Info(t.Context(), "alice")
	if err != nil || user.ID != created.ID {
		t.Fatalf("restored account ID = %q, error = %v", user.ID, err)
	}
	if err := run(); err == nil {
		t.Fatal("accepted an existing backup target")
	}
	if next, err := os.Stat(out); err != nil || next.Size() != info.Size() {
		t.Fatalf("backup was changed: %v", err)
	}
}

func TestServeHealthcheckAndSocketCleanup(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "127.0.0.2"} {
		t.Run(host, func(t *testing.T) { testServeHealthcheckAndSocketCleanup(t, host) })
	}
}

func testServeHealthcheckAndSocketCleanup(t *testing.T, host string) {
	t.Helper()
	env := commandEnv(t)
	listener, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		if host != "127.0.0.1" {
			t.Skipf("secondary loopback address unavailable: %v", err)
		}
		t.Fatal(err)
	}
	env["VELA_AUTH_LISTEN"] = listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	lookup := func(name string) (string, bool) { value, ok := env[name]; return value, ok }
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- execute(ctx, []string{"serve"}, lookup, io.Discard, io.Discard) }()
	deadline := time.After(5 * time.Second)
	for {
		err := execute(t.Context(), []string{"healthcheck"}, lookup, io.Discard, io.Discard)
		if err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("server stopped before its healthcheck succeeded: %v", err)
		case <-deadline:
			t.Fatalf("server did not become healthy: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
	}
	if _, err := os.Stat(env["VELA_AUTH_SOCKET"]); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
	if _, err := os.Stat(env["VELA_AUTH_SOCKET"]); !os.IsNotExist(err) {
		t.Fatalf("socket still present after shutdown: %v", err)
	}
}

func TestVersionDoesNotRequireConfiguration(t *testing.T) {
	var out bytes.Buffer
	if err := execute(t.Context(), []string{"version"}, func(string) (string, bool) {
		return "", false
	}, &out, io.Discard); err != nil || !strings.HasPrefix(out.String(), "vela-auth ") {
		t.Fatalf("version command: %v, %q", err, out.String())
	}
}
