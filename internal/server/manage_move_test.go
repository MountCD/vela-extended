package server_test

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/service"
)

func (h *harness) postManagement(cookie, action string, values url.Values) resp {
	values.Set("csrf", manageToken(cookie))
	return h.do("POST", "/_vela/"+action, "", strings.NewReader(values.Encode()), "Cookie", cookie, "Content-Type", "application/x-www-form-urlencoded", "Sec-Fetch-Site", "same-origin")
}

func TestWebRename(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	admin := service.Principal{Scope: api.ScopeAdmin}
	a := h.upload("a", "text")
	link := h.symlink(`{"source":"a","path":"alias"}`)
	for _, name := range []string{"one", "two", "three"} {
		h.upload("docs/"+name, name)
	}
	_, err := h.ts.Service.PatchDir(t.Context(), admin, "docs/", api.DirPolicyPatch{Title: api.Some("Docs")}, service.DirWriteOptions{IfNoneMatch: true})
	if err != nil {
		t.Fatal(err)
	}
	var signed api.Link
	h.admin("POST", api.RouteLinks, `{"path":"docs/one"}`).json(t, &signed)
	u, err := url.Parse(*signed.URL)
	if err != nil {
		t.Fatal(err)
	}
	post := func(path, name, id string, revision int64) resp {
		v := url.Values{"path": {path}, "name": {name}}
		if id != "" {
			v.Set("id", id)
			v.Set("revision", fmt.Sprint(revision))
		}
		return h.postManagement(cookie, "rename", v)
	}
	for _, tc := range []struct {
		id       string
		revision int64
	}{{link.ID, a.Revision}, {a.ID, a.Revision + 1}} {
		stale := post("a", "draft", tc.id, tc.revision)
		expectStatus(t, stale, 412)
		for _, field := range []string{`name="id" value="` + a.ID + `"`, fmt.Sprintf(`name="revision" value="%d"`, a.Revision), `value="a"`} {
			if !bytes.Contains(stale.body, []byte(field)) {
				t.Errorf("missing %s", field)
			}
		}
	}
	for _, tc := range []struct{ path, name, id, kind string }{{"a", "alias", a.ID, "file"}, {"a", "docs", a.ID, "directory"}, {"docs/", "a", "", "file"}} {
		result := post(tc.path, tc.name, tc.id, a.Revision)
		expectStatus(t, result, 409)
		if !bytes.Contains(result.body, []byte("A "+tc.kind+" with this name already exists.")) {
			t.Error("wrong conflict")
		}
	}
	expectStatus(t, post("a", "a", a.ID, a.Revision), 303)
	expectStatus(t, post("a", "A", a.ID, a.Revision), 303)
	expectStatus(t, post("alias", "shortcut", link.ID, link.Revision), 303)
	expectStatus(t, post("docs/", "archive", "", 0), 303)
	for path, old := range map[string]api.Object{"A": a, "shortcut": link} {
		obj, err := h.ts.Service.Stat(t.Context(), admin, path)
		if err != nil || obj.ID != old.ID || obj.Revision != old.Revision+1 {
			t.Errorf("rename %s: %+v %v", path, obj, err)
		}
	}
	for _, name := range []string{"one", "two", "three"} {
		expectStatus(t, h.as(cookie, "GET", "/archive/"+name), 200)
	}
	rule, err := h.ts.Service.ShowDir(t.Context(), admin, "archive/")
	if err != nil || rule.Rule == nil || rule.Rule.Title != "Docs" {
		t.Fatal("missing policy")
	}
	expectStatus(t, h.do("GET", u.RequestURI(), "", nil), 200)
	cookie = h.session(h.ts.Key(t, "restricted", api.ScopeRW, "archive/"))
	expectStatus(t, post("archive/", "other", "", 0), 404)
}

func TestWebMovePicker(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.Key(t, "scoped", api.ScopeRW, "team/"))
	h.upload("team/source/child", "x")
	h.upload("team/other/deep/file", "x")
	h.upload("outside/file", "x")
	form := h.as(cookie, "GET", "/_vela/move?path=team/source/")
	expectStatus(t, form, 200)
	for _, value := range []string{`name="selected" value="team/source/"`, `name="browse" value="team/other/"`, `name="at" value="team/"`} {
		if !bytes.Contains(form.body, []byte(value)) {
			t.Error(value)
		}
	}
	if bytes.Contains(form.body, []byte(`name="browse" value="team/source/"`)) || bytes.Contains(form.body, []byte("outside")) {
		t.Fatal("unexpected directory")
	}
	if bytes.Index(form.body, []byte(`name="go"`)) >= bytes.Index(form.body, []byte(`name="browse"`)) {
		t.Fatal("wrong default button")
	}
	values := url.Values{"selected": {"team/source/"}, "at": {"team/"}}
	for _, at := range []string{"team/other/", "team/other/deep/", "team/"} {
		values.Set("browse", at)
		page := h.postManagement(cookie, "move", values)
		expectStatus(t, page, 200)
		if !bytes.Contains(page.body, []byte(`name="at" value="`+at+`"`)) || !bytes.Contains(page.body, []byte(`name="selected" value="team/source/"`)) {
			t.Fatal("lost selection or location")
		}
	}
	values.Set("browse", "outside/")
	expectStatus(t, h.postManagement(cookie, "move", values), 404)
	values.Del("browse")
	values.Set("at", "")
	expectStatus(t, h.postManagement(cookie, "move", values), 404)
	values.Set("at", "team/")
	values.Set("action", "move")
	values.Del("selected")
	for i := range 1000 {
		path := fmt.Sprintf("team/item%d", i)
		h.upload(path, "x")
		values.Add("selected", path)
	}
	page := h.postManagement(cookie, "bulk", values)
	expectStatus(t, page, 200)
	values.Set("browse", "team/other/")
	page = h.postManagement(cookie, "move", values)
	expectStatus(t, page, 200)
	for _, path := range values["selected"] {
		if !bytes.Contains(page.body, []byte(`name="selected" value="`+path+`"`)) {
			t.Fatal(path)
		}
	}
}
