package authcmd

import (
	"context"
	"errors"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.xchunk.org/vela/internal/auth/account"
	"go.xchunk.org/vela/internal/auth/model"
	"go.xchunk.org/vela/internal/auth/store"
)

var accountTestIP = netip.MustParseAddr("192.0.2.1")

const firstPassword = "a new password for testing"
const secondPassword = "a second password for testing"

func openAccountTestStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "db", "auth.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func signIn(t *testing.T, accounts *account.Service, username, password string) (account.Session, string) {
	t.Helper()
	session, token, err := accounts.SignIn(t.Context(), account.SignInInput{
		Username: username, Password: password, IP: accountTestIP, UserAgent: strings.Repeat("x", 199) + "é",
	})
	if err != nil {
		t.Fatal(err)
	}
	return session, token
}

func prepareAccount(t *testing.T, accounts *account.Service, username string) (account.User, string) {
	t.Helper()
	user, temporary, err := accounts.Create(t.Context(), username)
	if err != nil {
		t.Fatal(err)
	}
	return user, temporary
}

func activateAccount(t *testing.T, accounts *account.Service, username string) (account.User, account.Session, string) {
	t.Helper()
	user, temporary := prepareAccount(t, accounts, username)
	_, setupToken := signIn(t, accounts, username, temporary)
	session, token, err := accounts.FinishSetup(t.Context(), setupToken, account.SetupInput{
		Password: firstPassword, ConfirmPassword: firstPassword, IP: accountTestIP,
	})
	if err != nil {
		t.Fatal(err)
	}
	return user, session, token
}

func TestSessionExpiryAndActivity(t *testing.T) {
	ctx := t.Context()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start
	accounts := account.NewWithSessionLimits(openAccountTestStore(t), func() time.Time { return now }, 2*time.Hour, 5*time.Hour)
	_, full, token := activateAccount(t, accounts, "alice")
	if full.ExpiresAt != start.Add(5*time.Hour) || len(full.UserAgent) != 199 {
		t.Fatalf("unexpected full session metadata: %+v", full)
	}
	for _, tc := range []struct {
		advance, seen time.Duration
	}{
		{59 * time.Minute, 0},
		{time.Hour, time.Hour},
		{time.Hour + time.Minute, time.Hour},
		{3 * time.Hour, 3 * time.Hour},
		{4 * time.Hour, 4 * time.Hour},
	} {
		now = start.Add(tc.advance)
		_, session, err := accounts.Resolve(ctx, token)
		if err != nil || session.LastSeenAt != start.Add(tc.seen) {
			t.Fatalf("resolve at %v: last seen %v, error %v", tc.advance, session.LastSeenAt, err)
		}
	}
	now = start.Add(5 * time.Hour)
	if _, _, err := accounts.Resolve(ctx, token); !errors.Is(err, account.ErrNotSignedIn) {
		t.Fatalf("absolute expiry: %v", err)
	}
	_, token = signIn(t, accounts, "alice", firstPassword)
	now = now.Add(2*time.Hour + time.Millisecond)
	if _, _, err := accounts.Resolve(ctx, token); !errors.Is(err, account.ErrNotSignedIn) {
		t.Fatalf("idle expiry: %v", err)
	}
}

func TestSetupExpiryAndRollback(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	db := openAccountTestStore(t)
	accounts := account.New(db, func() time.Time { return now })
	alice, temporary := prepareAccount(t, accounts, "alice")
	prepareAccount(t, accounts, "occupied")
	now = alice.TemporaryExpiresAt.Add(-time.Minute)
	initial, token := signIn(t, accounts, "alice", temporary)
	if !initial.ExpiresAt.Equal(*alice.TemporaryExpiresAt) {
		t.Fatal("setup expiration extends beyond the temporary password")
	}
	in := account.SetupInput{Username: "OCCUPIED", Password: firstPassword, ConfirmPassword: firstPassword, IP: accountTestIP}
	if _, _, err := accounts.FinishSetup(ctx, token, in); !errors.Is(err, account.ErrUsernameTaken) {
		t.Fatalf("setup name collision: %v", err)
	}
	if _, _, err := accounts.ResolveSetup(ctx, token); err != nil {
		t.Fatal("name collision revoked the setup session", err)
	}
	signIn(t, accounts, "alice", temporary)
	now = *alice.TemporaryExpiresAt
	in.Username = "alice"
	if _, _, err := accounts.FinishSetup(ctx, token, in); !errors.Is(err, account.ErrNotSignedIn) {
		t.Fatalf("expired setup: %v", err)
	}
	if _, _, err := accounts.SignIn(ctx, account.SignInInput{Username: "alice", Password: temporary, IP: accountTestIP}); !errors.Is(err, account.ErrInvalidCredentials) {
		t.Fatalf("expired password: %v", err)
	}
}

func TestCredentialChangesAndRevocation(t *testing.T) {
	ctx := t.Context()
	db := openAccountTestStore(t)
	accounts := account.New(db, time.Now)
	user, current, token := activateAccount(t, accounts, "alice")
	other, otherToken := signIn(t, accounts, "alice", firstPassword)
	before, err := db.Credentials(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err = accounts.ChangeUsername(ctx, token, "ALICE", firstPassword, accountTestIP); err != nil {
		t.Fatal(err)
	}
	renamed, err := db.Credentials(ctx, "alice")
	if err != nil || renamed.Generation != before.Generation || renamed.User.Username != "ALICE" {
		t.Fatalf("case-only rename changed identity or generation: %v", err)
	}
	if err = accounts.RevokeSession(ctx, "another-user", other.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err = accounts.Resolve(ctx, otherToken); err != nil {
		t.Fatal("rename or another user revoked a session", err)
	}
	if err = accounts.RevokeOthers(ctx, user.ID, current.ID); err != nil {
		t.Fatal(err)
	}
	assertSignedOut(t, accounts, otherToken)
	_, otherToken = signIn(t, accounts, "alice", firstPassword)
	beforeRotation, err := db.Credentials(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	newToken, err := accounts.ChangePassword(ctx, token, account.ChangePasswordInput{
		CurrentPassword: firstPassword, NewPassword: secondPassword, ConfirmPassword: secondPassword, IP: accountTestIP,
	})
	if err != nil {
		t.Fatal(err)
	}
	if newToken == token {
		t.Fatal("password change reused the token")
	}
	afterRotation, err := db.Credentials(ctx, "alice")
	if err != nil || afterRotation.Generation != beforeRotation.Generation+1 {
		t.Fatalf("password rotation must advance generation once: %v", err)
	}
	assertSignedOut(t, accounts, token)
	assertSignedOut(t, accounts, otherToken)
	if _, session, resolveErr := accounts.Resolve(ctx, newToken); resolveErr != nil || session.ID != current.ID {
		t.Fatalf("password change replaced the current session ID: %v", resolveErr)
	}
	sessions, err := accounts.Sessions(ctx, user.ID)
	if err != nil || len(sessions) != 1 || sessions[0].ID != current.ID {
		t.Fatalf("unexpected sessions after password change: %v, %v", sessions, err)
	}
	if _, err = accounts.SetDisabled(ctx, "alice", true); err != nil {
		t.Fatal(err)
	}
	assertSignedOut(t, accounts, newToken)
	if _, _, err = accounts.SignIn(ctx, account.SignInInput{Username: "alice", Password: secondPassword, IP: accountTestIP}); !errors.Is(err, account.ErrInvalidCredentials) {
		t.Fatalf("disabled sign-in: %v", err)
	}
	if _, err = accounts.SetDisabled(ctx, "alice", false); err != nil {
		t.Fatal(err)
	}
	assertSignedOut(t, accounts, newToken)
	one, oneToken := signIn(t, accounts, "alice", secondPassword)
	if err = accounts.RevokeSession(ctx, user.ID, one.ID); err != nil {
		t.Fatal(err)
	}
	assertSignedOut(t, accounts, oneToken)
	_, twoToken := signIn(t, accounts, "alice", secondPassword)
	if err = accounts.SignOut(ctx, twoToken); err != nil {
		t.Fatal(err)
	}
	assertSignedOut(t, accounts, twoToken)
	_, lastToken := signIn(t, accounts, "alice", secondPassword)
	if _, err = accounts.RevokeAll(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	assertSignedOut(t, accounts, lastToken)
}

func assertSignedOut(t *testing.T, accounts *account.Service, token string) {
	t.Helper()
	if _, _, err := accounts.Resolve(t.Context(), token); !errors.Is(err, account.ErrNotSignedIn) {
		t.Fatalf("revoked session resolved: %v", err)
	}
}

type beforeSessionWrite struct {
	*store.Store
	afterVerify func()
}

func (r beforeSessionWrite) StartSession(ctx context.Context, build func() model.LoginWrite) error {
	r.afterVerify()
	return r.Store.StartSession(ctx, build)
}

func TestSignInRejectsConcurrentReset(t *testing.T) {
	db := openAccountTestStore(t)
	accounts := account.New(db, time.Now)
	_, temporary := prepareAccount(t, accounts, "alice")
	racing := account.New(beforeSessionWrite{Store: db, afterVerify: func() {
		if _, _, err := accounts.ResetPassword(t.Context(), "alice"); err != nil {
			t.Fatal(err)
		}
	}}, time.Now)
	if _, token, err := racing.SignIn(t.Context(), account.SignInInput{Username: "alice", Password: temporary, IP: accountTestIP}); token != "" || !errors.Is(err, account.ErrInvalidCredentials) {
		t.Fatalf("sign-in accepted an invalidated password: %v", err)
	}
}

func TestSignInSharesLimiterAcrossUserExistence(t *testing.T) {
	accounts := account.New(openAccountTestStore(t), time.Now)
	prepareAccount(t, accounts, "known")
	for _, username := range []string{"known", "unknown"} {
		for i := range 11 {
			ip := netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 10)})
			_, _, err := accounts.SignIn(t.Context(), account.SignInInput{
				Username: username, Password: strings.Repeat("x", 1025), IP: ip,
			})
			if i < 10 {
				if !errors.Is(err, account.ErrInvalidCredentials) {
					t.Fatalf("failure %d: %v", i, err)
				}
			} else {
				var throttled account.ErrThrottled
				if !errors.As(err, &throttled) || throttled.RetryAfter <= 0 {
					t.Fatalf("expected username throttle: %v", err)
				}
			}
		}
	}
}

func TestSignInRefreshesLegacyPasswordHash(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expiry := now.Add(time.Hour)
	db := openAccountTestStore(t)
	const old = "$argon2id$v=19$m=32768,t=2,p=1$MDEyMzQ1Njc4OWFiY2RlZg$b2kA8UMgA4T/bbfPJdo2ijZ5mdt7yIteLAhcIb5Rdp8"
	if err := db.InsertUser(ctx, model.User{ID: "legacy", Username: "legacy", TemporaryExpiresAt: &expiry}, old, now); err != nil {
		t.Fatal(err)
	}
	accounts := account.New(db, func() time.Time { return now })
	signIn(t, accounts, "legacy", "password")
	credentials, err := db.Credentials(ctx, "legacy")
	if err != nil || credentials.PasswordHash == old || credentials.Generation != 0 {
		t.Fatalf("unexpected credential refresh: %v", err)
	}
	ok, outdated, err := (account.Hasher{}).Verify(ctx, "password", credentials.PasswordHash)
	if err != nil || !ok || outdated {
		t.Fatalf("refreshed hash did not verify at the current cost: %v", err)
	}
}

func TestSetupSessionLifecycle(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	db := openAccountTestStore(t)
	accounts := account.New(db, func() time.Time { return now })
	_, password := prepareAccount(t, accounts, "pending")
	setup, first := signIn(t, accounts, "pending", password)
	if !setup.ExpiresAt.Equal(now.Add(10 * time.Minute)) {
		t.Fatalf("setup expiry: %v", setup.ExpiresAt)
	}
	if _, _, err := accounts.Resolve(ctx, first); !errors.Is(err, account.ErrNotSignedIn) {
		t.Fatalf("setup accepted as full session: %v", err)
	}
	now = now.Add(10 * time.Minute)
	if _, _, err := accounts.ResolveSetup(ctx, first); !errors.Is(err, account.ErrNotSignedIn) {
		t.Fatalf("setup still active at exact expiry: %v", err)
	}
	_, first = signIn(t, accounts, "pending", password)
	_, second := signIn(t, accounts, "pending", password)
	input := account.SetupInput{Password: firstPassword, ConfirmPassword: firstPassword, IP: accountTestIP}
	_, full, err := accounts.FinishSetup(ctx, first, input)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{first, second, full} {
		if _, _, err = accounts.FinishSetup(ctx, invalid, input); !errors.Is(err, account.ErrNotSignedIn) {
			t.Fatalf("setup accepted a consumed or full session: %v", err)
		}
	}
	credentials, err := db.Credentials(ctx, "pending")
	if err != nil || credentials.Generation != 1 || credentials.User.TemporaryExpiresAt != nil {
		t.Fatalf("setup did not activate and advance generation: %v", err)
	}
}

type beforeCredentialWrite struct {
	*store.Store
	afterVerify func()
}

func (r beforeCredentialWrite) ChangeCredentials(ctx context.Context, tokenHash []byte, expected model.Credentials,
	change model.CredentialChange, clock func() time.Time, idle time.Duration) error {
	r.afterVerify()
	return r.Store.ChangeCredentials(ctx, tokenHash, expected, change, clock, idle)
}

func TestRevocationRejectsStaleCredentialWrite(t *testing.T) {
	for _, keepSession := range []bool{false, true} {
		name := "current session deleted"
		if keepSession {
			name = "generation advances with current session retained"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			db := openAccountTestStore(t)
			accounts := account.New(db, time.Now)
			user, current, token := activateAccount(t, accounts, "alice")
			racing := account.New(beforeCredentialWrite{Store: db, afterVerify: func() {
				var err error
				if keepSession {
					err = accounts.RevokeOthers(ctx, user.ID, current.ID)
				} else {
					err = accounts.SignOut(ctx, token)
				}
				if err != nil {
					t.Fatal(err)
				}
			}}, time.Now)
			if err := racing.ChangeUsername(ctx, token, "newname", firstPassword, accountTestIP); !errors.Is(err, account.ErrNotSignedIn) {
				t.Fatalf("stale credential update: %v", err)
			}
			if _, err := accounts.Info(ctx, "alice"); err != nil {
				t.Fatalf("stale snapshot renamed account: %v", err)
			}
			if keepSession {
				if _, _, err := accounts.Resolve(ctx, token); err != nil {
					t.Fatalf("generation advance unexpectedly invalidated current session: %v", err)
				}
			}
		})
	}
}

func TestAdministrativeGenerationAndStatus(t *testing.T) {
	ctx := t.Context()
	db := openAccountTestStore(t)
	accounts := account.New(db, time.Now)
	_, initial := prepareAccount(t, accounts, "alice")

	for _, step := range []struct {
		name       string
		generation int64
		disabled   bool
		operation  func() error
	}{
		{"create", 0, false, nil},
		{"disable", 1, true, func() error { _, err := accounts.SetDisabled(ctx, "alice", true); return err }},
		{"revoke", 2, true, func() error { _, err := accounts.RevokeAll(ctx, "alice"); return err }},
		{"reset", 3, true, func() error {
			_, password, err := accounts.ResetPassword(ctx, "alice")
			if err == nil && (password == initial || password == "") {
				t.Fatal("reset reused the initial password")
			}
			return err
		}},
		{"enable", 4, false, func() error { _, err := accounts.SetDisabled(ctx, "alice", false); return err }},
	} {
		if step.operation != nil {
			if err := step.operation(); err != nil {
				t.Fatal(step.name, err)
			}
		}
		snapshot, err := db.Credentials(ctx, "alice")
		if err != nil || snapshot.Generation != step.generation || snapshot.User.Disabled != step.disabled || snapshot.User.TemporaryExpiresAt == nil {
			t.Fatalf("%s: wrong generation or status (%v)", step.name, err)
		}
	}
	if _, _, err := accounts.SignIn(ctx, account.SignInInput{Username: "alice", Password: initial, IP: accountTestIP}); !errors.Is(err, account.ErrInvalidCredentials) {
		t.Fatalf("enable revived a reset password: %v", err)
	}
}

func TestAccountStatusOperationMatrix(t *testing.T) {
	ctx := t.Context()
	db := openAccountTestStore(t)
	accounts := account.New(db, time.Now)
	_, _, full := activateAccount(t, accounts, "alice")
	_, other := signIn(t, accounts, "alice", firstPassword)
	before, err := db.Credentials(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	_, temp, err := accounts.ResetPassword(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	after, err := db.Credentials(ctx, "alice")
	if err != nil || after.Generation != before.Generation+1 || after.User.TemporaryExpiresAt == nil {
		t.Fatalf("reset did not return active account to pending: %v", err)
	}
	assertSignedOut(t, accounts, full)
	assertSignedOut(t, accounts, other)
	_, setup := signIn(t, accounts, "alice", temp)
	if _, err = accounts.SetDisabled(ctx, "alice", true); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status, token, password            string
		allowSetup, allowFull, allowSignIn bool
	}{
		{"disabled", setup, temp, false, false, false},
		{"pending", "", temp, true, false, true},
		{"active", "", firstPassword, false, true, true},
	} {
		if tc.status == "pending" {
			if _, err = accounts.SetDisabled(ctx, "alice", false); err != nil {
				t.Fatal(err)
			}
		}
		session, issued, signInErr := accounts.SignIn(ctx, account.SignInInput{
			Username: "alice", Password: tc.password, IP: accountTestIP,
		})
		if tc.allowSignIn {
			if signInErr != nil {
				t.Fatalf("%s sign-in: %v", tc.status, signInErr)
			}
			tc.token = issued
		} else if !errors.Is(signInErr, account.ErrInvalidCredentials) {
			t.Fatalf("%s sign-in: %v", tc.status, signInErr)
		}
		_, _, fullErr := accounts.Resolve(ctx, tc.token)
		_, _, setupErr := accounts.ResolveSetup(ctx, tc.token)
		if (fullErr == nil) != tc.allowFull || (setupErr == nil) != tc.allowSetup {
			t.Fatalf("%s resolution: full %v, setup %v", tc.status, fullErr, setupErr)
		}
		if !tc.allowFull {
			if err = accounts.ChangeUsername(ctx, tc.token, "alice2", tc.password, accountTestIP); !errors.Is(err, account.ErrNotSignedIn) {
				t.Fatalf("%s rename: %v", tc.status, err)
			}
			if _, err = accounts.ChangePassword(ctx, tc.token, account.ChangePasswordInput{
				CurrentPassword: tc.password, NewPassword: secondPassword, ConfirmPassword: secondPassword, IP: accountTestIP,
			}); !errors.Is(err, account.ErrNotSignedIn) {
				t.Fatalf("%s password change: %v", tc.status, err)
			}
		} else if session.Kind != "full" {
			t.Fatal("active account did not receive a full session")
		}
		in := account.SetupInput{Password: firstPassword, ConfirmPassword: firstPassword, IP: accountTestIP}
		if _, _, err = accounts.FinishSetup(ctx, tc.token, in); tc.allowSetup && err != nil ||
			!tc.allowSetup && !errors.Is(err, account.ErrNotSignedIn) {
			t.Fatalf("%s setup: %v", tc.status, err)
		}
	}
}
