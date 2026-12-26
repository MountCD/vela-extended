package server_test

import (
	"bytes"
	"net/url"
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
