package service_test

import (
	"testing"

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
