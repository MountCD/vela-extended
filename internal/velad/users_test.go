package velad

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"go.xchunk.org/vela/internal/auth/adminclient"
)

func TestUserCommandProcess(t *testing.T) {
	if os.Getenv("VELA_TEST_USER_PROCESS") == "1" {
		os.Exit(Main(context.Background(), os.Args[3:]))
	}
}

func TestUserCommandOutput(t *testing.T) {
	expiry := time.Date(2026, 12, 26, 11, 0, 0, 0, time.FixedZone("example", 3600))
	user := adminclient.User{ID: "account-id", Username: "alice", Status: "pending", TemporaryExpiresAt: &expiry}
	credential := "\n\nUsername            alice\nUser ID             account-id\nTemporary password  temporary-fixture\nExpires             2026-12-26 10:00 UTC\nPassword change     required at first sign-in\n"
	details := "\n\nUsername      alice\nUser ID       account-id\nStatus        pending\nLast sign-in  —\nSessions      0\n"
	for _, tc := range []struct {
		operation, username, stdout, stderr, code string
		status                                    int
	}{
		{operation: "create", username: "alice", stdout: "User created" + credential},
		{operation: "reset-password", username: "alice", stdout: "Password reset" + credential},
		{operation: "list", stdout: "ID          USERNAME  STATUS   LAST SIGN-IN\naccount-id  alice     pending  —\n"},
		{operation: "info", username: "alice", stdout: "User details" + details},
		{operation: "disable", username: "alice", stdout: "User disabled" + details},
		{operation: "enable", username: "alice", stdout: "User enabled" + details},
		{operation: "revoke-sessions", username: "alice", stdout: "Sessions revoked" + details},
		{"info", "bad-request", "", "velad: invalid account request\n", "invalid_request", 400},
		{"create", "not valid", "", "velad: invalid account name \"not valid\"\n", "invalid_username", 400},
		{"info", "missing", "", "velad: no account named \"missing\"\n", "unknown_user", 404},
		{"create", "duplicate", "", "velad: account name \"duplicate\" is already taken\n", "username_taken", 409},
		{"info", "broken", "", "velad: internal error from Vela Auth\n", "internal", 500},
	} {
		t.Run(tc.operation+"/"+tc.username, func(t *testing.T) {
			dir, err := os.MkdirTemp("", "vela-cli-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			socket := filepath.Join(dir, "admin.sock")
			listener, err := net.Listen("unix", socket)
			if err != nil {
				t.Fatal(err)
			}
			server := &http.Server{
				ReadHeaderTimeout: time.Second,
				Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					if r.Host != "localhost" || r.Header.Get("Content-Type") != "application/json" {
						t.Errorf("unexpected admin request host %q or content type %q", r.Host, r.Header.Get("Content-Type"))
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					var input struct {
						Username string `json:"username"`
					}
					if err := json.NewDecoder(r.Body).Decode(&input); err != nil ||
						r.Method != http.MethodPost || r.URL.Path != "/users/"+tc.operation || input.Username != tc.username {
						t.Errorf("unexpected admin request: %s %s, username %q, decode error %v", r.Method, r.URL.Path, input.Username, err)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					if tc.code != "" {
						w.WriteHeader(tc.status)
						_ = json.NewEncoder(w).Encode(adminclient.Error{Code: tc.code})
						return
					}
					result := adminclient.AdminResult{Issuer: "https://auth.example.com", User: &user}
					switch tc.operation {
					case "list":
						result.User = nil
						result.Users = []adminclient.User{user}
					case "create", "reset-password":
						result.TemporaryPassword = "temporary-fixture"
					}
					_ = json.NewEncoder(w).Encode(result)
				}),
			}
			go func() { _ = server.Serve(listener) }()
			t.Cleanup(func() { _ = server.Close() })

			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			args := []string{"-test.run=^TestUserCommandProcess$", "--", "user", tc.operation}
			if tc.username != "" {
				args = append(args, tc.username)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, executable, args...)
			cmd.Env = append(os.Environ(), "VELA_TEST_USER_PROCESS=1", "VELA_AUTH_SOCKET="+socket)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err = cmd.Run()
			wantExit := 0
			if tc.code != "" {
				wantExit = 1
			}
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != wantExit || stdout.String() != tc.stdout || stderr.String() != tc.stderr {
				t.Fatalf("run error %v, stdout %q, stderr %q; want exit %d, stdout %q, stderr %q", err, stdout.String(), stderr.String(), wantExit, tc.stdout, tc.stderr)
			}
		})
	}
}
