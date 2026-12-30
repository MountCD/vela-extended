package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/domain"
)

func TestAccountRepositories(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a := domain.Account{ID: "a", Issuer: "issuer", Subject: "subject", Name: "old", CreatedAt: t0, UpdatedAt: t0}
	home := domain.Space{Prefix: "homes/a/", Kind: "personal", AccountID: a.ID, CreatedAt: t0}
	dir := domain.SavedDirectory{ID: "d", Prefix: "homes/a/p/", CreatorAccountID: a.ID}
	entry := domain.DirectoryTrashEntry{ID: "d", OriginalPrefix: dir.Prefix, CreatorAccountID: a.ID, DeletedAt: t0, DeletedBy: "account:a", GroupID: "g", GroupBase: dir.Prefix, GroupKind: "directory"}
	session := domain.AccountSession{IDHash: []byte("hash"), AccountID: a.ID, AccessToken: "token", CreatedAt: t0, LastSeenAt: t0, ExpiresAt: t0.Add(time.Hour)}
	check(s.Update(ctx, func(tx *Tx) error {
		root, err := tx.HomesPrefix(ctx)
		check(err)
		if root != "" {
			t.Fatal(root)
		}
		check(tx.SetHomesPrefix(ctx, "homes/"))
		check(tx.InsertAccount(ctx, a))
		if tx.InsertAccount(ctx, domain.Account{ID: "b", Issuer: a.Issuer, Subject: a.Subject}) == nil {
			t.Fatal("duplicate identity")
		}
		check(tx.UpdateAccountName(ctx, a.ID, "new", t0.Add(time.Minute)))
		check(tx.InsertSpace(ctx, home))
		check(tx.InsertSpace(ctx, domain.Space{Prefix: "projects/", Kind: "shared", CreatedAt: t0}))
		if tx.InsertSpace(ctx, domain.Space{Prefix: "bad/", Kind: "personal"}) == nil {
			t.Fatal("missing owner")
		}
		check(tx.InsertSavedDirectory(ctx, dir))
		check(tx.InsertSavedDirectory(ctx, domain.SavedDirectory{ID: "k", Prefix: "projects/p/"}))
		check(tx.UpdateSavedDirectoryPrefix(ctx, "k", "projects/q/"))
		check(tx.DeleteSavedDirectory(ctx, dir.ID))
		check(tx.InsertDirectoryTrash(ctx, entry))
		check(tx.InsertAccountSession(ctx, session))
		check(tx.TouchAccountSession(ctx, session.IDHash, t0.Add(time.Minute)))
		return tx.TouchAccountSession(ctx, session.IDHash, t0)
	}))
	root, err := s.HomesPrefix(ctx)
	check(err)
	if root != "homes/" {
		t.Fatal(root)
	}
	a.Name = "new"
	a.UpdatedAt = t0.Add(time.Minute)
	got, err := s.AccountByIdentity(ctx, a.Issuer, a.Subject)
	check(err)
	if got != a {
		t.Fatal(got)
	}
	got, err = s.AccountByID(ctx, a.ID)
	check(err)
	if got != a {
		t.Fatal(got)
	}
	space, err := s.SpaceByAccount(ctx, a.ID)
	check(err)
	if space != home {
		t.Fatal(space)
	}
	spaces, err := s.Spaces(ctx)
	check(err)
	if len(spaces) != 2 || spaces[0] != home || spaces[1].AccountID != "" {
		t.Fatal(spaces)
	}
	for _, prefix := range []string{"homes/", "homes/a/p/"} {
		spaces, err = s.SpacesOverlapping(ctx, prefix)
		check(err)
		if len(spaces) != 1 || spaces[0] != home {
			t.Fatal(spaces)
		}
	}
	saved, err := s.SavedDirectoryByPrefix(ctx, "projects/q/")
	check(err)
	if saved.ID != "k" || saved.CreatorAccountID != "" {
		t.Fatal(saved)
	}
	dirs, err := s.SavedDirectoriesWithin(ctx, "projects/")
	check(err)
	if len(dirs) != 1 || dirs[0] != saved {
		t.Fatal(dirs)
	}
	members, err := s.DirectoryTrashGroup(ctx, "g")
	check(err)
	if len(members) != 1 || members[0] != entry {
		t.Fatal(members)
	}
	members, err = s.DirectoryTrashWithin(ctx, "homes/")
	check(err)
	if len(members) != 1 || members[0] != entry {
		t.Fatal(members)
	}
	active, err := s.AccountSessionByHash(ctx, session.IDHash)
	check(err)
	if active.AccessToken != session.AccessToken || active.LastSeenAt != t0.Add(time.Minute) {
		t.Fatal(active.LastSeenAt)
	}
	backup := filepath.Join(t.TempDir(), "copy.db")
	check(s.Snapshot(ctx, backup))
	copyDB, err := Open(ctx, backup)
	check(err)
	defer copyDB.Close()
	for _, table := range []string{"accounts", "spaces", "account_sessions", "saved_directories", "directory_trash"} {
		var count int
		check(copyDB.w.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
		if count == 0 {
			t.Fatal(table)
		}
	}
	// At the idle cutoff, only expiration can remove the touched session.
	idleCutoff := active.LastSeenAt
	idle := session
	idle.IDHash = []byte("idle")
	idle.ExpiresAt = session.ExpiresAt.Add(time.Hour)
	idle.LastSeenAt = idleCutoff.Add(-time.Millisecond)
	boundary := idle
	boundary.IDHash = []byte("boundary")
	boundary.LastSeenAt = idleCutoff
	other := entry
	other.ID = "other"
	other.OriginalPrefix = "homes/a/p/sub/"
	check(s.Update(ctx, func(tx *Tx) error {
		check(tx.InsertDirectoryTrash(ctx, other))
		check(tx.InsertAccountSession(ctx, idle))
		check(tx.InsertAccountSession(ctx, boundary))
		n, err := tx.DeleteStaleAccountSessions(ctx, session.ExpiresAt, idleCutoff)
		check(err)
		if n != 2 {
			t.Fatal(n)
		}
		for _, hash := range [][]byte{session.IDHash, idle.IDHash} {
			if _, err := tx.AccountSessionByHash(ctx, hash); !errors.Is(err, domain.ErrNotFound) {
				t.Fatalf("stale session %q: %v", hash, err)
			}
		}
		remaining, err := tx.AccountSessionByHash(ctx, boundary.IDHash)
		check(err)
		if !reflect.DeepEqual(remaining, boundary) {
			t.Fatal(remaining)
		}
		check(tx.DeleteAccountSession(ctx, boundary.IDHash))
		check(tx.InsertAccountSession(ctx, session))
		check(tx.DeleteAccountSession(ctx, session.IDHash))
		check(tx.InsertAccountSession(ctx, session))
		n, err = tx.DeleteAccountSessions(ctx, a.ID)
		check(err)
		if n != 1 {
			t.Fatal(n)
		}
		return tx.DeleteDirectoryTrash(ctx, entry.ID)
	}))
	members, err = s.DirectoryTrashGroup(ctx, entry.GroupID)
	check(err)
	if len(members) != 1 || members[0] != other {
		t.Fatal(members)
	}
}

func TestMigrateAccountsKeepsV7Data(t *testing.T) {
	testMigrateAccounts(t, 7)
}

// SeedV7Groups prepares the database for the service migration test.
func SeedV7Groups(t *testing.T, path string) {
	t.Helper()
	ctx := context.Background()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	migrateTo(t, s, 7)
	err = s.Update(ctx, func(tx *Tx) error {
		for _, group := range []string{"restore", "purge"} {
			for _, name := range []string{"a", "b"} {
				obj := newObject(group+"/"+name, api.Private)
				entry := domain.TrashEntry{ID: obj.ID, Object: obj, DeletedAt: t0, GroupID: group, GroupKind: "selection"}
				if err := tx.InsertTrash(ctx, entry); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMigrateAccountsKeepsReleaseData(t *testing.T) {
	testMigrateAccounts(t, 6)
}

func testMigrateAccounts(t *testing.T, version int) {
	t.Helper()
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	migrateTo(t, s, version)
	live := newObject("docs/live", api.Private)
	old := newObject("docs/old", api.Private)
	trash := domain.TrashEntry{ID: "trash", Object: old, DeletedAt: t0, Seq: 1}
	link := domain.Link{ID: "link", ObjectID: live.ID, SigningKeyID: "sign", Filename: "live", CreatedAt: t0, ExpiresAt: t0.Add(time.Hour)}
	session := domain.WebSession{IDHash: []byte("session"), KeyID: "key", CreatedAt: t0, LastSeenAt: t0, ExpiresAt: t0.Add(time.Hour)}
	err = s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertObject(ctx, live); err != nil {
			return err
		}
		if version == 6 {
			// The release schema has no group columns.
			_, err := tx.tx.ExecContext(ctx, `INSERT INTO trash
				(id, object_id, original_path, kind, blob_id, size, sha256, content_type, disposition, visibility,
				 title, description, tags, created_at, updated_at, revision, deleted_at, seq)
				VALUES (?, ?, ?, 'file', ?, 1, '00', 'text/plain', 'inline', 'private', '', '', '["a"]', ?, ?, 1, ?, 1)`,
				trash.ID, old.ID, old.Path, old.BlobID, ms(t0), ms(t0), ms(t0))
			if err != nil {
				return err
			}
			if _, err := tx.tx.ExecContext(ctx, "UPDATE counters SET value = 1 WHERE name = 'trash'"); err != nil {
				return err
			}
		} else {
			trash.GroupID, trash.GroupBase, trash.GroupKind = "group", "docs/", "directory"
			if err := tx.InsertTrash(ctx, trash); err != nil {
				return err
			}
		}
		if err := tx.InsertSigningKey(ctx, domain.SigningKey{ID: "sign", Secret: []byte("test"), CreatedAt: t0}); err != nil {
			return err
		}
		if err := tx.InsertLink(ctx, link); err != nil {
			return err
		}
		if err := tx.InsertAPIKey(ctx, domain.APIKey{ID: "key", Name: "test", Scope: "ro", SecretHash: []byte("test"), CreatedAt: t0}); err != nil {
			return err
		}
		return tx.InsertWebSession(ctx, session)
	})
	if err != nil {
		t.Fatal(err)
	}
	from, to, err := s.Migrate(ctx)
	if err != nil || from != version || to < 8 {
		t.Fatalf("migration %d to %d: %v", from, to, err)
	}
	if got, err := s.ObjectByID(ctx, live.ID); err != nil || !reflect.DeepEqual(got, live) {
		t.Fatalf("object: %+v %v", got, err)
	}
	if got, err := s.LinkByID(ctx, "link"); err != nil || got.Link != link {
		t.Fatalf("link: %+v %v", got, err)
	}
	if got, err := s.WebSessionByHash(ctx, session.IDHash); err != nil || !reflect.DeepEqual(got, session) {
		t.Fatalf("session: %+v %v", got, err)
	}
	if got, err := s.TrashByID(ctx, trash.ID); err != nil || !reflect.DeepEqual(got, trash) {
		t.Fatalf("trash: %+v %v", got, err)
	}
	if version == 6 {
		return
	}
	group, err := s.TrashGroup(ctx, "group")
	if err != nil || len(group) != 1 || group[0].Object.ID != old.ID {
		t.Fatalf("group: %v %v", group, err)
	}
}
