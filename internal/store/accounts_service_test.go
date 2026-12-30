package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/service"
	"go.xchunk.org/vela/internal/store"
	"go.xchunk.org/vela/internal/wire"
)

func TestMigratedFileGroups(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store.SeedV7Groups(t, filepath.Join(dir, wire.DatabaseFile))
	st, err := wire.OpenStorage(ctx, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc, err := wire.NewService(st, nil, nil, service.Options{
		DefaultVisibility: api.Private, MaxUpload: 1024, MaxCreate: 1024,
		LinkDefaultTTL: time.Hour, LinkMaxTTL: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	admin := service.Principal{KeyID: "admin", Scope: api.ScopeAdmin}
	groups, _, err := svc.ListTrashGroups(ctx, admin, 0, 10)
	if err != nil || len(groups) != 2 || groups[0].ID != "purge" || groups[1].ID != "restore" {
		t.Fatalf("groups: %+v %v", groups, err)
	}
	for _, group := range groups {
		if group.Count != 2 || group.Kind != "selection" {
			t.Fatal(group)
		}
	}
	n, err := svc.RestoreGroup(ctx, admin, "restore", "")
	if err != nil || n != 2 {
		t.Fatalf("restored: %d %v", n, err)
	}
	for _, path := range []string{"restore/a", "restore/b"} {
		if _, err := svc.Stat(ctx, admin, path); err != nil {
			t.Fatal(err)
		}
	}
	groups, _, err = svc.ListTrashGroups(ctx, admin, 0, 10)
	if err != nil || len(groups) != 1 || groups[0].ID != "purge" || groups[0].Count != 2 {
		t.Fatalf("remaining groups: %+v %v", groups, err)
	}
	result, err := svc.PurgeTrash(ctx, admin, nil)
	if err != nil || result.Purged != 2 {
		t.Fatalf("purge: %+v %v", result, err)
	}
	groups, _, err = svc.ListTrashGroups(ctx, admin, 0, 10)
	if err != nil || len(groups) != 0 {
		t.Fatalf("after purge: %+v %v", groups, err)
	}
}
