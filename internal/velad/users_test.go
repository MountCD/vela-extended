package velad

import (
	"bytes"
	"testing"
	"time"

	"go.xchunk.org/vela/internal/auth/adminclient"
)

func TestUserCommandOutput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	env := Env{Stdout: &stdout, Stderr: &stderr}
	expiry := time.Date(2026, 12, 26, 11, 0, 0, 0, time.FixedZone("example", 3600))
	user := adminclient.User{ID: "account-id", Username: "alice", Status: "pending", TemporaryExpiresAt: &expiry}
	result := adminclient.AdminResult{Issuer: "https://auth.example.com", User: &user, TemporaryPassword: "temporary-fixture"}
	if err := writeUserResult(env, "create", result); err != nil {
		t.Fatal(err)
	}
	want := "User created\n\nUsername            alice\nUser ID             account-id\nTemporary password  temporary-fixture\nExpires             2026-12-26 10:00 UTC\nPassword change     required at first sign-in\n"
	if stdout.String() != want || stderr.Len() != 0 {
		t.Fatalf("unexpected create output: %q", stdout.String())
	}
	stdout.Reset()
	result.Users = []adminclient.User{user}
	if err := writeUserResult(env, "list", result); err != nil {
		t.Fatal(err)
	}
	want = "ID          USERNAME  STATUS   LAST SIGN-IN\naccount-id  alice     pending  —\n"
	if stdout.String() != want {
		t.Fatalf("unexpected list output: %q", stdout.String())
	}
}

func TestUserCommandErrors(t *testing.T) {
	for code, want := range map[string]string{
		"invalid_request": "invalid account request", "invalid_username": `invalid account name "bob"`,
		"unknown_user": `no account named "bob"`, "username_taken": `account name "bob" is already taken`,
		"internal": "internal error from Vela Auth",
	} {
		if result := userCommandError("bob", &adminclient.Error{Code: code}); result.Error() != want {
			t.Errorf("%s: %q, want %q", code, result, want)
		}
	}
}
