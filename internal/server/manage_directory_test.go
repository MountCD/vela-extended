package server_test

import (
	"bytes"
	"html"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"go.xchunk.org/vela/api"
)

func TestManageDirectorySettings(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	scoped := h.session(h.ts.Key(t, "scoped", api.ScopeRW, "docs/"))
	h.upload("docs/a", "a")
	const route = "/_vela/directory/edit"
	expectStatus(t, h.as(scoped, "GET", route+"?path="), 404)
	root := h.as(cookie, "GET", route+"?path=")
	expectStatus(t, root, 200)
	if bytes.Contains(root.body, []byte(`name="hidden"`)) {
		t.Fatal("root hidden field")
	}
	form := h.as(cookie, "GET", route+"?path=docs/")
	if !bytes.Contains(form.body, []byte(`type="checkbox"`)) || !bytes.Contains(form.body, []byte(`name="revision" value="0"`)) {
		t.Fatal("missing initial fields")
	}
	values := url.Values{"path": {"docs/"}, "apply": {"1"}, "revision": {"0"}, "title": {"First"}, "description": {"Notes"}, "index": {"inherit"}, "noindex": {"on"}, "hidden": {"true"}}
	post := func() resp { return h.submitSettings(cookie, "directory/edit", values) }
	expectStatus(t, post(), 303)
	stale := post()
	expectStatus(t, stale, 412)
	if !bytes.Contains(stale.body, []byte(`name="revision" value="1"`)) || !bytes.Contains(stale.body, []byte("entry changed")) {
		t.Fatal("missing conflict")
	}
	values.Set("revision", "1")
	values.Set("title", "Second")
	values.Del("hidden")
	expectStatus(t, post(), 303)
	page := h.as(cookie, "GET", "/docs/")
	if !bytes.Contains(page.body, []byte("Second")) || !bytes.Contains(page.body, []byte("Notes")) {
		t.Fatal("missing directory text")
	}
	form = h.as(cookie, "GET", route+"?path=docs/")
	if bytes.Contains(form.body, []byte(" checked")) {
		t.Fatal("hidden still checked")
	}
	values.Set("path", "")
	values.Set("revision", "0")
	expectStatus(t, post(), 303)
}

func TestManageScopedDirectory(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.Key(t, "scoped", api.ScopeRW, "docs/"))
	h.upload("docs/a", "a", api.HeaderVisibility, "private")
	for _, action := range []string{"directory/edit", "visibility"} {
		route := "/_vela/" + action + "?path="
		expectStatus(t, h.as(cookie, "GET", route+"other/"), 404)
		form := h.as(cookie, "GET", route+"docs/")
		expectStatus(t, form, 200)
		values := url.Values{"apply": {"1"}}
		if action == "directory/edit" {
			values.Set("path", "docs/")
			values.Set("revision", "0")
			values.Set("index", "inherit")
			values.Set("noindex", "inherit")
			values.Set("title", "Scoped")
		} else {
			values.Set("selected", "docs/")
			values.Set("visibility", "public")
			version := regexp.MustCompile(`name="selection_version" value="([^"]+)"`).FindSubmatch(form.body)
			if version == nil {
				t.Fatal("missing selection version")
			}
			values.Set("selection_version", string(version[1]))
		}
		result := h.submitSettings(cookie, action, values)
		expectStatus(t, result, 303)
		if !strings.HasPrefix(result.header.Get("Location"), "/_vela/directory?path=docs%2F") {
			t.Fatalf("redirect outside scope: %s", result.header.Get("Location"))
		}
	}
	expectStatus(t, h.do("GET", "/docs/a", "", nil), 200)
}

func TestManageDirectoryDescription(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	const path = "docs/"
	expectStatus(t, h.admin("PATCH", api.DirRoute(path), `{"description":"\r\none\r\ntwo"}`), 200)
	form := h.as(cookie, "GET", "/_vela/directory/edit?path=docs/")
	if !regexp.MustCompile(`<textarea [^>]*name="description"[^>]*>\n\r?\none\r?\ntwo</textarea>`).MatchString(html.UnescapeString(string(form.body))) {
		t.Fatal("missing multiline description")
	}
	values := url.Values{"path": {path}, "apply": {"1"}, "revision": {"1"}, "index": {"inherit"}, "noindex": {"inherit"}, "title": {"Docs"}, "description": {"\r\none\r\ntwo"}}
	check := func(want string) {
		t.Helper()
		expectStatus(t, h.submitSettings(cookie, "directory/edit", values), 303)
		var dir api.EffectiveDir
		h.admin("GET", api.DirRoute(path), "").json(t, &dir)
		if dir.Rule == nil || dir.Rule.Description != want {
			t.Fatalf("description mismatch: %+v", dir.Rule)
		}
	}
	check("\r\none\r\ntwo")
	values.Set("revision", "2")
	text := strings.Repeat("a", api.MaxDescriptionRunes-2) + "\nb"
	values.Set("description", strings.ReplaceAll(text, "\n", "\r\n"))
	check(text)
}

func TestManageDirectoryHiddenRetry(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	const route = "/_vela/directory/edit?path=docs/"
	checkbox := regexp.MustCompile(`<input type="checkbox" [^>]*name="hidden"[^>]*>`)
	check := func(page resp, checked bool) {
		t.Helper()
		input := checkbox.Find(page.body)
		if !bytes.Contains(input, []byte(`value="true"`)) || bytes.Contains(input, []byte(" checked")) != checked {
			t.Fatalf("unexpected checkbox: %s", input)
		}
	}
	check(h.as(cookie, "GET", route), false)
	values := url.Values{"path": {"docs/"}, "apply": {"1"}, "revision": {"0"}, "index": {"inherit"}, "noindex": {"inherit"}, "title": {strings.Repeat("x", api.MaxTitleRunes+1)}, "hidden": {""}}
	retry := h.submitSettings(cookie, "directory/edit", values)
	expectStatus(t, retry, 422)
	check(retry, true)
	values.Set("title", "Docs")
	values.Set("hidden", "true")
	expectStatus(t, h.submitSettings(cookie, "directory/edit", values), 303)
	check(h.as(cookie, "GET", route), true)
}
