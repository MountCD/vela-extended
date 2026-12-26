package service_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/service"
	"go.xchunk.org/vela/internal/wire"
)

type beforeWrite struct {
	service.Store
	change func()
}

func (s beforeWrite) Update(ctx context.Context, fn func(service.Writer) error) error {
	s.change()
	return s.Store.Update(ctx, fn)
}

func TestWebAuthorityIsRechecked(t *testing.T) { checkAuthority(t, true) }
func TestBearerAuthorityIsStable(t *testing.T) { checkAuthority(t, false) }

func checkAuthority(t *testing.T, web bool) {
	t.Helper()
	for _, op := range []string{"Upload", "Patch", "PatchBatch", "moveRequests", "writeDir", "TrashBatch", "RestoreGroup"} {
		for _, tc := range []struct {
			name, scope, prefix string
			revoked             any
			want                error
		}{
			{"revoked", "rw", "", 1, service.ErrUnauthorized},
			{"scope", "ro", "", nil, service.ErrForbidden},
			{"prefix", "rw", "other/", nil, service.ErrForbidden},
		} {
			t.Run(op+"/"+tc.name, func(t *testing.T) {
				e := newEnv(t)
				key, err := e.svc.CreateKey(e.ctx, "writer", api.ScopeRW, "")
				if err != nil {
					t.Fatal(err)
				}
				p, err := e.svc.Authenticate(e.ctx, key.Full)
				if err != nil {
					t.Fatal(err)
				}
				if web {
					login, err := e.svc.SignIn(e.ctx, key.Full)
					if err != nil {
						t.Fatal(err)
					}
					p, err = e.svc.ResolveWebPrincipal(e.ctx, login.ID)
					if err != nil {
						t.Fatal(err)
					}
				}
				const path = "docs/x"
				e.put(path, "old", api.Private)
				paths := []string{path}
				var group service.TrashGroup
				if op == "RestoreGroup" {
					group, err = e.svc.TrashBatch(e.ctx, e.admin, paths)
					if err != nil {
						t.Fatal(err)
					}
				}
				blobs := e.countFiles("blobs")
				db, err := sql.Open("sqlite", filepath.Join(e.dataDir, wire.DatabaseFile))
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				// data_version changes only for commits by another connection.
				db.SetMaxOpenConns(1)
				version := func() int {
					var n int
					if err := db.QueryRowContext(e.ctx, "PRAGMA data_version").Scan(&n); err != nil {
						t.Fatal(err)
					}
					return n
				}
				before := version()
				changed := false
				service.DecorateStore(e.svc, func(real service.Store) service.Store {
					return beforeWrite{real, func() {
						if changed {
							t.Fatal("unexpected second write")
						}
						changed = true
						if _, err := db.ExecContext(e.ctx, "UPDATE api_keys SET scope=?, prefix=?, revoked_at=? WHERE id=?", tc.scope, tc.prefix, tc.revoked, p.KeyID); err != nil {
							t.Fatal(err)
						}
					}}
				})
				title := api.Optional[string]{Set: true, Value: "new"}
				patch := api.ObjectPatch{Title: title}
				switch op {
				case "Upload":
					_, _, err = e.svc.Upload(e.ctx, p, service.UploadInput{Path: path, Body: strings.NewReader("new"), ContentLength: 3})
				case "Patch":
					_, err = e.svc.Patch(e.ctx, p, path, patch, 0)
				case "PatchBatch":
					_, err = e.svc.PatchBatch(e.ctx, p, paths, service.BatchPatch{Patch: patch})
				case "moveRequests":
					_, err = e.svc.Move(e.ctx, p, api.MoveRequest{From: path, To: "docs/y"})
				case "writeDir":
					_, err = e.svc.PatchDir(e.ctx, p, "docs/", api.DirPolicyPatch{Title: title}, service.DirWriteOptions{})
				case "TrashBatch":
					_, err = e.svc.TrashBatch(e.ctx, p, paths)
				case "RestoreGroup":
					_, err = e.svc.RestoreGroup(e.ctx, p, group.ID, "dest/")
				}
				if !changed {
					t.Fatalf("did not reach transaction: %v", err)
				}
				if web {
					wantErr(t, err, tc.want)
					if version() != before || blobs != e.countFiles("blobs") {
						t.Fatal("refusal changed database or blob count")
					}
				} else if err != nil || version() == before {
					t.Fatalf("bearer write failed: %v", err)
				}
			})
		}
	}
}
