package service_test

import (
	"strings"
	"testing"
	"time"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/service"
)

func TestMoveBatchRollback(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.put("a/file", "a", api.Private)
	e.put("b", "b", api.Private)
	e.put("dest/b", "existing", api.Public)
	_, err := e.svc.MoveBatch(e.ctx, e.admin, []api.MoveRequest{
		{From: "a/", To: "dest/a/", Recursive: true},
		{From: "b", To: "dest/b"},
	}, service.MoveOptions{})
	wantErr(t, err, service.ErrAlreadyExists)
	if _, err := e.svc.Stat(e.ctx, e.admin, "a/file"); err != nil {
		t.Fatal(err)
	}
}

func TestRenameOccupiedDirectory(t *testing.T) {
	e := newEnv(t)
	e.put("docs/one", "one", api.Private)
	e.put("archive/other", "other", api.Private)
	req := api.MoveRequest{From: "docs/", To: "archive/", Recursive: true}
	_, err := e.svc.MoveBatch(e.ctx, e.admin, []api.MoveRequest{req}, service.MoveOptions{Rename: true})
	wantErr(t, err, service.ErrConflict)
	if _, err := e.svc.Stat(e.ctx, e.admin, "docs/one"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.MoveWithPolicies(e.ctx, e.admin, req); err != nil {
		t.Fatal(err)
	}
}

func TestRenameDirectoryWithPrivateTarget(t *testing.T) {
	e := newEnv(t)
	e.put("team/docs/one", "one", api.Private)
	e.put("private/file", "secret", api.Private)
	_, _, err := e.svc.CreateSymlink(e.ctx, e.admin, api.CreateSymlinkRequest{
		Source: "private/file", Path: "team/archive/link",
	})
	if err != nil {
		t.Fatal(err)
	}
	p := e.principal(api.ScopeRW, "team/")
	req := api.MoveRequest{From: "team/docs/", To: "team/archive/", Recursive: true}
	check := func() {
		t.Helper()
		_, err := e.svc.MoveBatch(e.ctx, p, []api.MoveRequest{req}, service.MoveOptions{Rename: true})
		wantErr(t, err, service.ErrConflict)
		if _, err := e.svc.Stat(e.ctx, p, "team/docs/one"); err != nil {
			t.Fatal(err)
		}
	}
	check()
	if _, err := e.svc.Delete(e.ctx, e.admin, service.DeleteParams{Path: "private/file"}); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestRenameDirectoryWithExpiredChild(t *testing.T) {
	e := newEnv(t)
	e.put("docs/one", "one", api.Private)
	e.put("archive/other", "other", api.Private)
	_, err := e.svc.Patch(e.ctx, e.admin, "archive/other", api.ObjectPatch{
		ExpiresAt: api.Some(t0.Add(time.Hour)),
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(2 * time.Hour)
	req := api.MoveRequest{From: "docs/", To: "archive/", Recursive: true}
	_, err = e.svc.MoveBatch(e.ctx, e.admin, []api.MoveRequest{req}, service.MoveOptions{Rename: true})
	wantErr(t, err, service.ErrConflict)
}

func TestRenameDirectoryConcurrentUpload(t *testing.T) {
	e := newEnv(t)
	e.put("docs/one", "one", api.Private)
	writer := e.sibling(nil)
	service.DecorateStore(e.svc, func(real service.Store) service.Store {
		return beforeWrite{real, func() {
			_, _, err := writer.Upload(e.ctx, e.admin, service.UploadInput{Path: "archive/other", Body: strings.NewReader("other"), ContentLength: 5})
			if err != nil {
				t.Fatal(err)
			}
		}}
	})
	req := api.MoveRequest{From: "docs/", To: "archive/", Recursive: true}
	_, err := e.svc.MoveBatch(e.ctx, e.admin, []api.MoveRequest{req}, service.MoveOptions{Rename: true})
	wantErr(t, err, service.ErrConflict)
	for _, path := range []string{"docs/one", "archive/other"} {
		if _, err := e.svc.Stat(e.ctx, e.admin, path); err != nil {
			t.Fatal(err)
		}
	}
}
