package service_test

import (
	"testing"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/service"
)

func TestAccountAccess(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	account := func(sub, name string) service.Principal {
		p, err := e.svc.Account(e.ctx, "https://auth.example.org", sub, name)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	alice := account("1", "alice")
	bob := account("2", "bob")
	if renamed := account("1", "renamed"); renamed.Home != alice.Home || renamed.UserID != alice.UserID {
		t.Fatal("account identity changed")
	}
	path := alice.Home + "docs/file"
	o := e.put(path, "secret", api.Public)
	if o.Visibility != api.Private {
		t.Fatal("personal file published")
	}
	_, err := e.svc.CreateLink(e.ctx, e.admin, api.CreateLinkRequest{Path: path})
	wantErr(t, err, service.ErrForbidden)
	if err := e.svc.SetGrant(e.ctx, alice, bob.UserID, alice.Home+"docs/", api.ScopeRW); err != nil {
		t.Fatal(err)
	}
	bob = account("2", "bob").ForPath(path)
	if bob.Prefix != alice.Home+"docs/" {
		t.Fatalf("share prefix: %q", bob.Prefix)
	}
	if err := e.svc.SetGrant(e.ctx, alice, bob.UserID, alice.Home+"docs/", ""); err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Patch(e.ctx, bob, path, api.ObjectPatch{Title: api.Some("stale")}, 0)
	wantErr(t, err, service.ErrForbidden)
}

func TestPersonalMoveAndRestore(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	p, err := e.svc.Account(e.ctx, "https://auth.example.org", "1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	e.put("file", "content", api.Public)
	_, err = e.svc.Move(e.ctx, e.admin, api.MoveRequest{From: "file", To: p.Home + "file"})
	if err != nil {
		t.Fatal(err)
	}
	o, err := e.svc.Stat(e.ctx, p, p.Home+"file")
	if err != nil || o.Visibility != api.Private {
		t.Fatalf("move: %+v %v", o, err)
	}
	e.put("second", "content", api.Public)
	group, err := e.svc.TrashBatch(e.ctx, e.admin, []string{"second"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.RestoreGroup(e.ctx, e.admin, group.ID, p.Home)
	if err != nil {
		t.Fatal(err)
	}
	o, err = e.svc.Stat(e.ctx, p, p.Home+"second")
	if err != nil || o.Visibility != api.Private {
		t.Fatalf("restore: %+v %v", o, err)
	}
}
