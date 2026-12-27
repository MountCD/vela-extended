package store

import (
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.xchunk.org/vela/internal/auth/model"
)

func openTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "auth", "auth.sqlite")
	db, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, path
}

func TestAuthPragmasAndModes(t *testing.T) {
	db, path := openTestStore(t)
	assertConnectionPragmas(t, db.db)
	if runtime.GOOS != "windows" {
		for name, mode := range map[string]os.FileMode{path: 0600, filepath.Dir(path): 0700} {
			info, err := os.Stat(name)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != mode {
				t.Errorf("%s mode = %o, want %o", name, info.Mode().Perm(), mode)
			}
		}
	}
}

func TestBackupSourcePragmas(t *testing.T) {
	_, path := openTestStore(t)
	source, err := openSQLite(path, "mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	assertConnectionPragmas(t, source)
	if _, err := source.ExecContext(t.Context(), "INSERT INTO settings (name, value) VALUES ('probe', X'01')"); err == nil {
		t.Fatal("backup source accepted a write")
	}
}

func assertConnectionPragmas(t *testing.T, db *sql.DB) {
	t.Helper()
	// Force the pool to close the connection. Check the newly opened
	// connection independently on each pass.
	db.SetMaxIdleConns(0)
	for range 2 {
		conn, err := db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for pragma, want := range map[string]string{
			"journal_mode": "wal", "foreign_keys": "1", "busy_timeout": "5000", "synchronous": "2",
		} {
			var got string
			if err := conn.QueryRowContext(t.Context(), "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
				t.Errorf("%s = %q, %v; want %q", pragma, got, err, want)
			}
		}
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if db.Stats().MaxIdleClosed < 2 || db.Stats().MaxOpenConnections != 1 {
		t.Fatal("did not check reopened connections in a single-connection pool")
	}
}

func TestAuthRefusesDraftSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db", "auth.sqlite")
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	draft, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer draft.Close()
	if _, err := draft.ExecContext(t.Context(), `CREATE TABLE sessions (id_hash BLOB PRIMARY KEY) STRICT;
		INSERT INTO sessions(id_hash) VALUES (X'01');
		PRAGMA user_version=1;`); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), path); err == nil || !strings.Contains(err.Error(), "new database file") {
		t.Fatalf("draft schema open = %v", err)
	}
	var count int
	if err := draft.QueryRowContext(t.Context(), "SELECT count(*) FROM sessions").Scan(&count); err != nil || count != 1 {
		t.Fatalf("draft sessions = %d, %v", count, err)
	}
}

func TestSnapshotUsesLiteralDestination(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows cannot create the literal :memory: filename")
	}
	db, _ := openTestStore(t)
	t.Chdir(t.TempDir())
	const destination = ":memory:"
	if err := db.Snapshot(t.Context(), destination); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(destination)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() == 0 {
		t.Fatal("snapshot file is empty")
	}
}

func TestAuthRefusesNewerSchema(t *testing.T) {
	db, path := openTestStore(t)
	execSQL(t, db, "PRAGMA user_version=999")
	if _, err := Open(t.Context(), path); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("newer schema open = %v", err)
	}
}

func TestAuthOpenInTwoProcesses(t *testing.T) {
	const variable = "VELA_AUTH_TEST_DATABASE_IN_CHILD"
	if path := os.Getenv(variable); path != "" {
		db, err := Open(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if err := db.Ping(t.Context()); err != nil {
			t.Fatal(err)
		}
		return
	}
	_, path := openTestStore(t)
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(t.Context(), binary, "-test.run=^TestAuthOpenInTwoProcesses$") // #nosec G204 -- reexecutes the current test binary
	child.Env = append(os.Environ(), variable+"="+path)
	if output, err := child.CombinedOutput(); err != nil {
		t.Fatalf("second process could not open the database: %v\n%s", err, output)
	}
}

func execSQL(t *testing.T, db *Store, query string, args ...any) {
	t.Helper()
	if _, err := db.db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func putSession(t *testing.T, db *Store, id, kind string, lastSeen, expires time.Time) {
	t.Helper()
	execSQL(t, db, `INSERT INTO sessions
		(id,token_hash,user_id,kind,amr,auth_time,created_at,last_seen_at,expires_at)
		VALUES(?,?,'user',?,'pwd',?,?,?,?)`,
		id, []byte(id), kind, lastSeen.UnixMilli(), lastSeen.UnixMilli(), lastSeen.UnixMilli(), expires.UnixMilli())
}

func TestSessionDeletionCascades(t *testing.T) {
	db, _ := openTestStore(t)
	ctx := t.Context()
	now := time.Now()
	execSQL(t, db, "INSERT INTO users(id,username,password_hash,created_at,updated_at) VALUES('user','alice','hash',0,0)")
	putSession(t, db, "session", "full", now, now.Add(time.Hour))
	id := "session"
	request := model.AuthRequest{
		ID: "request", SessionID: &id, ClientID: "vela", BindingHash: []byte("binding"),
		CreatedAt: now.UnixMilli(), ExpiresAt: now.Add(time.Hour).UnixMilli(),
	}
	if err := db.CreateAuthRequest(ctx, request); err != nil {
		t.Fatal(err)
	}
	token := model.AccessToken{ID: "token", SessionID: id, AuthRequestID: request.ID, ExpiresAt: request.ExpiresAt}
	if err := db.CreateAccessToken(ctx, token); err != nil {
		t.Fatal(err)
	}
	if got, err := db.AuthRequestByID(ctx, request.ID); err != nil || !reflect.DeepEqual(got, request) {
		t.Fatalf("request: %+v, %v", got, err)
	}
	if got, err := db.AccessTokenByID(ctx, token.ID); err != nil || got != token {
		t.Fatalf("token: %+v, %v", got, err)
	}
	if err := db.DeleteSession(ctx, []byte(id)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AuthRequestByID(ctx, request.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("authorization request survived revocation: %v", err)
	}
	if _, err := db.AccessTokenByID(ctx, token.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("access token survived revocation: %v", err)
	}
}

func TestCleanupExpiresOnlyIntendedRows(t *testing.T) {
	db, _ := openTestStore(t)
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)
	idle := 30 * time.Minute
	execSQL(t, db, "INSERT INTO users(id,username,password_hash,created_at,updated_at) VALUES('user','alice','hash',0,0)")
	putSession(t, db, "expired", "full", now, now)
	putSession(t, db, "idle", "full", now.Add(-idle-time.Millisecond), now.Add(time.Hour))
	putSession(t, db, "boundary", "full", now.Add(-idle), now.Add(time.Hour))
	putSession(t, db, "active", "full", now, now.Add(time.Hour))
	putSession(t, db, "setup", "setup", now.Add(-idle-time.Millisecond), now.Add(time.Hour))
	for id, end := range map[string]time.Time{"expired": now, "live": now.Add(time.Millisecond)} {
		if err := db.CreateAccessToken(ctx, model.AccessToken{ID: id, SessionID: "active", AuthRequestID: "past-request", ExpiresAt: end.UnixMilli()}); err != nil {
			t.Fatal(err)
		}
	}
	for id, end := range map[string]time.Time{"old": now.Add(-time.Hour), "recent": now.Add(-time.Hour + time.Millisecond)} {
		if err := db.CreateAuthRequest(ctx, model.AuthRequest{ID: id, BindingHash: []byte("binding"), ExpiresAt: end.UnixMilli()}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Cleanup(ctx, now, idle); err != nil {
		t.Fatal(err)
	}
	for table, ids := range map[string]string{
		"sessions": "active,boundary,setup", "access_tokens": "live", "auth_requests": "recent",
	} {
		var got string
		query := "SELECT group_concat(id, ',' ORDER BY id) FROM " + table
		if err := db.db.QueryRowContext(ctx, query).Scan(&got); err != nil || got != ids {
			t.Errorf("%s: %q, %v; want %q", table, got, err, ids)
		}
	}
}

func TestSigningKeysAndSettings(t *testing.T) {
	db, _ := openTestStore(t)
	ctx := t.Context()
	key := model.SigningKey{ID: "key", PKCS8: []byte("test"), CreatedAt: 123}
	if err := db.CreateSigningKey(ctx, key); err != nil {
		t.Fatal(err)
	}
	if got, err := db.SigningKeys(ctx); err != nil || !reflect.DeepEqual(got, []model.SigningKey{key}) {
		t.Fatalf("keys: %+v, %v", got, err)
	}
	if err := db.SetSetting(ctx, "example", []byte("value")); err != nil {
		t.Fatal(err)
	}
	if got, err := db.Setting(ctx, "example"); err != nil || string(got) != "value" {
		t.Fatalf("setting: %q, %v", got, err)
	}
}
