package adminsock

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestListenAdminSocketLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket permissions")
	}
	dir := filepath.Join(t.TempDir(), "private")
	path := filepath.Join(dir, "admin.sock")
	listener, err := ListenAdmin(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ListenAdmin(path); err == nil {
		t.Fatal("second listener replaced a live socket")
	}
	if err = listener.Close(); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]os.FileMode{dir: 0700} {
		info, err := os.Stat(name)
		if err != nil || info.Mode().Perm() != want {
			t.Fatalf("directory permissions: %v", err)
		}
	}
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	if err = stale.Close(); err != nil {
		t.Fatal(err)
	}
	listener, err = ListenAdmin(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("socket permissions: %v", err)
	}
	occupied := filepath.Join(dir, "occupied")
	if err = os.WriteFile(occupied, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ListenAdmin(occupied); err == nil {
		t.Fatal("non-socket path was accepted")
	}
	if contents, err := os.ReadFile(occupied); err != nil || string(contents) != "fixture" {
		t.Fatal("non-socket file was replaced")
	}
}
