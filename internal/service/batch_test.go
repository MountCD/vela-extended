package service_test

import (
	"errors"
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
	groups, _, err := e.svc.ListTrashGroups(e.ctx, e.admin, 0, 100)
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
	groups, _, err := e.svc.ListTrashGroups(e.ctx, p, 0, 100)
	if err != nil || len(groups) != 0 {
		t.Fatalf("groups: %+v %v", groups, err)
	}
	_, err = e.svc.TrashGroupInfo(e.ctx, p, group.ID)
	wantErr(t, err, service.ErrNotFound)
	_, err = e.svc.RestoreGroup(e.ctx, p, group.ID, "")
	wantErr(t, err, service.ErrNotFound)
}

func TestCountSelection(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"a", "d/b", "d/c"} {
		e.put(path, "x", api.Private)
	}
	for _, tc := range []struct {
		paths []string
		want  int
		kind  error
	}{
		{[]string{"a"}, 1, nil}, {[]string{"d/"}, 2, nil}, {[]string{"a", "d/"}, 3, nil}, {[]string{"missing"}, 0, service.ErrNotFound},
	} {
		n, err := e.svc.CountSelection(e.ctx, e.admin, tc.paths)
		if n != tc.want || !errors.Is(err, tc.kind) {
			t.Errorf("%v: %d %v", tc.paths, n, err)
		}
	}
}

func TestTrashGroupPages(t *testing.T) {
	e := newEnv(t)
	add := func() string {
		e.put("d/a", "x", api.Private)
		g, err := e.svc.TrashBatch(e.ctx, e.admin, []string{"d/a"})
		if err != nil {
			t.Fatal(err)
		}
		return g.ID
	}
	var ids []string
	for range 250 {
		ids = append(ids, add())
	}
	for _, limit := range []int{0, 1001} {
		_, _, err := e.svc.ListTrashGroups(e.ctx, e.admin, 0, limit)
		wantErr(t, err, service.ErrInvalidRequest)
	}
	for _, p := range []service.Principal{e.admin, e.principal(api.ScopeRW, "d/")} {
		var before int64
		left := len(ids)
		for {
			groups, next, err := e.svc.ListTrashGroups(e.ctx, p, before, 100)
			if err != nil || len(groups) != min(left, 100) {
				t.Fatalf("left %d: %d %v", left, len(groups), err)
			}
			for _, g := range groups {
				left--
				if g.ID != ids[left] || g.Seq <= 0 || before > 0 && g.Seq >= before {
					t.Fatalf("unexpected group %v", g)
				}
				before = g.Seq
			}
			if left == 0 {
				if next != 0 {
					t.Fatal(next)
				}
				break
			}
			if next != before {
				t.Fatalf("cursor %d, want %d", next, before)
			}
			if left == len(ids)-100 {
				ids = append(ids, add())
			}
		}
	}
}
