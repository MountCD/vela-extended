package service_test

import (
	"testing"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/service"
)

func TestTrashBatch(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	first := e.put("docs/a", "a", api.Private)
	e.put("docs/z", "z", api.Public)
	group, err := e.svc.TrashBatch(e.ctx, e.admin, []string{"docs/"})
	if err != nil || group.Count != 2 {
		t.Fatalf("delete: %+v %v", group, err)
	}
	groups, err := e.svc.ListTrashGroups(e.ctx, e.admin)
	if err != nil || len(groups) != 1 || groups[0].Path != "docs/" {
		t.Fatalf("groups: %+v %v", groups, err)
	}
	e.put("docs/z", "new", api.Private)
	_, err = e.svc.RestoreGroup(e.ctx, e.admin, group.ID, "")
	wantErr(t, err, service.ErrAlreadyExists)
	_, err = e.svc.Stat(e.ctx, e.admin, "docs/a")
	wantErr(t, err, service.ErrNotFound)
	count, err := e.svc.RestoreGroup(e.ctx, e.admin, group.ID, "other/")
	if err != nil || count != 2 {
		t.Fatalf("restore: %d %v", count, err)
	}
	o, err := e.svc.Stat(e.ctx, e.admin, "other/docs/a")
	if err != nil || o.ID != first.ID {
		t.Fatalf("restored object: %+v %v", o, err)
	}
}

func TestTrashBatchPartialAccess(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.put("docs/a", "a", api.Private)
	e.put("other/b", "b", api.Private)
	group, err := e.svc.TrashBatch(e.ctx, e.admin, []string{"docs/", "other/"})
	if err != nil {
		t.Fatal(err)
	}
	p := service.Principal{Scope: api.ScopeRW, Prefix: "docs/"}
	groups, err := e.svc.ListTrashGroups(e.ctx, p)
	if err != nil || len(groups) != 0 {
		t.Fatalf("groups: %+v %v", groups, err)
	}
	_, err = e.svc.RestoreGroup(e.ctx, p, group.ID, "")
	wantErr(t, err, service.ErrNotFound)
}
