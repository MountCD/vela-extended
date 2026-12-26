package service_test

import (
	"testing"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/service"
)

func TestPatchObjectRefusesReplacedFile(t *testing.T) { checkReplacement(t, false) }
func TestMoveBatchRefusesReplacedFile(t *testing.T)   { checkReplacement(t, true) }
func checkReplacement(t *testing.T, move bool) {
	t.Helper()
	e := newEnv(t)
	old := e.put("a", "old", api.Private)
	if _, err := e.svc.Delete(e.ctx, e.admin, service.DeleteParams{Path: "a"}); err != nil {
		t.Fatal(err)
	}
	replacement := e.put("a", "new", api.Private)
	if replacement.ID == old.ID || replacement.Revision != 1 || old.Revision != 1 {
		t.Fatal("expected independent first revisions")
	}
	edit := func(expect service.Precondition) error {
		if move {
			_, err := e.svc.MoveBatch(e.ctx, e.admin, []api.MoveRequest{{From: "a", To: "b"}}, service.MoveOptions{Expect: expect})
			return err
		}
		_, err := e.svc.PatchObject(e.ctx, e.admin, "a", api.ObjectPatch{Title: api.Optional[string]{Set: true, Value: "changed"}}, expect)
		return err
	}
	err := edit(service.Precondition{ID: old.ID, Revision: old.Revision})
	wantErr(t, err, service.ErrPreconditionFailed)
	if err.Error() != "the object at a was replaced" {
		t.Fatal(err)
	}
	wantErr(t, edit(service.Precondition{Revision: 2}), service.ErrPreconditionFailed)
	got, err := e.svc.Stat(e.ctx, e.admin, "a")
	if err != nil || got.ID != replacement.ID || got.Revision != 1 {
		t.Fatalf("replacement changed: %+v %v", got, err)
	}
	if err := edit(service.Precondition{ID: replacement.ID, Revision: 1}); err != nil {
		t.Fatal(err)
	}
}
func TestMoveBatchPreconditionNeedsSingleFile(t *testing.T) {
	e := newEnv(t)
	for _, reqs := range [][]api.MoveRequest{{{Recursive: true}}, {{}, {}}} {
		_, err := e.svc.MoveBatch(e.ctx, e.admin, reqs, service.MoveOptions{Expect: service.Precondition{Revision: 1}})
		wantErr(t, err, service.ErrInvalidRequest)
	}
}
