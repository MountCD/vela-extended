package service_test

import (
	"testing"
	"time"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/domain"
	"go.xchunk.org/vela/internal/service"
	"go.xchunk.org/vela/internal/store"
)

func TestEnsureAccount(t *testing.T) {
	e := newEnv(t)
	ensure := func(issuer, subject, name string) domain.Account {
		t.Helper()
		a, err := e.svc.EnsureAccount(e.ctx, issuer, subject, name)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	first := ensure("issuer", "subject", "alice")
	if got := ensure("issuer", "subject", "alice"); got != first {
		t.Fatal(got)
	}
	e.clock.Advance(time.Minute)
	renamed := ensure("issuer", "subject", "bob")
	if renamed.ID != first.ID || renamed.Name != "bob" || !renamed.UpdatedAt.After(first.UpdatedAt) {
		t.Fatal(renamed)
	}
	second := ensure("issuer", "other", "bob")
	third := ensure("other", "subject", "bob")
	if second.ID == first.ID || third.ID == first.ID || second.ID == third.ID {
		t.Fatal("identity collision")
	}
	for _, a := range []domain.Account{first, second, third} {
		space, err := e.storage.DB.SpaceByAccount(e.ctx, a.ID)
		if err != nil || space.Prefix != "homes/"+a.ID+"/" || space.Kind != "personal" {
			t.Fatalf("space: %v %v", space, err)
		}
	}
}

func TestEnsureAccountConcurrent(t *testing.T) {
	e := newEnv(t)
	results := make(chan domain.Account, 20)
	for range 20 {
		go func() {
			a, err := e.svc.EnsureAccount(e.ctx, "issuer", "subject", "alice")
			if err != nil {
				t.Error(err)
			}
			results <- a
		}()
	}
	first := <-results
	for range 19 {
		if got := <-results; got != first {
			t.Fatal(got)
		}
	}
	spaces, err := e.storage.DB.Spaces(e.ctx)
	if err != nil || len(spaces) != 1 {
		t.Fatalf("spaces: %v %v", spaces, err)
	}
}

func TestEnsureAccountConflicts(t *testing.T) {
	for _, kind := range []string{"object", "below", "trash", "trash at root", "policy", "saved", "directory trash", "shared"} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t)
			switch kind {
			case "object":
				e.put("homes", "x", api.Private)
			case "below":
				e.put("homes/x", "x", api.Private)
			case "trash", "trash at root":
				path := "homes/x"
				if kind == "trash at root" {
					path = "homes"
				}
				e.put(path, "x", api.Private)
				if _, err := e.svc.TrashBatch(e.ctx, e.admin, []string{path}); err != nil {
					t.Fatal(err)
				}
			default:
				err := e.storage.DB.Update(e.ctx, func(tx *store.Tx) error {
					switch kind {
					case "policy":
						return tx.PutDirPolicy(e.ctx, api.DirPolicy{Prefix: "homes/x/", Index: api.IndexOff, NoIndex: "off", Revision: 1})
					case "saved":
						return tx.InsertSavedDirectory(e.ctx, domain.SavedDirectory{ID: "d", Prefix: "homes/x/"})
					case "directory trash":
						return tx.InsertDirectoryTrash(e.ctx, domain.DirectoryTrashEntry{ID: "d", OriginalPrefix: "homes/x/", GroupID: "g", DeletedAt: t0})
					default:
						return tx.InsertSpace(e.ctx, domain.Space{Prefix: "homes/x/", Kind: "shared", CreatedAt: t0})
					}
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			_, err := e.svc.EnsureAccount(e.ctx, "issuer", "subject", "alice")
			wantErr(t, err, service.ErrConflict)
			if err.Error() != "homes/ is already in use; set VELA_HOMES_PREFIX to an unused directory" {
				t.Fatal(err)
			}
			root, err := e.storage.DB.HomesPrefix(e.ctx)
			if err != nil || root != "" {
				t.Fatalf("root: %q %v", root, err)
			}
		})
	}
}
