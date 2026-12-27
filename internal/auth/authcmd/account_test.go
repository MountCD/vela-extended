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
