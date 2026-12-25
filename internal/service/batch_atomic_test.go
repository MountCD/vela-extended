package service_test

import (
	"fmt"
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
	})
	wantErr(t, err, service.ErrAlreadyExists)
	if _, err := e.svc.Stat(e.ctx, e.admin, "a/file"); err != nil {
		t.Fatal(err)
	}
}

func TestPatchBatchRollback(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.put("a", "a", api.Private)
	e.put("b", "b", api.Private)
	tags := make([]string, api.MaxTags)
	for i := range tags {
		tags[i] = fmt.Sprintf("tag%d", i)
	}
	_, err := e.svc.Patch(e.ctx, e.admin, "b", api.ObjectPatch{Tags: api.Some(tags)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.PatchBatch(e.ctx, e.admin, []string{"a", "b"}, service.BatchPatch{
		AddTags: []string{"new"}, Patch: api.ObjectPatch{Visibility: api.Some(api.Public)},
	})
	if err == nil {
		t.Fatal("expected tag limit error")
	}
	o, err := e.svc.Stat(e.ctx, e.admin, "a")
	if err != nil || len(o.Tags) != 0 || o.Visibility != api.Private {
		t.Fatalf("partial patch: %+v %v", o, err)
	}
}
