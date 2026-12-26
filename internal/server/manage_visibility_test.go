package server_test

import (
	"bytes"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"go.xchunk.org/vela/api"
)

func (h *harness) submitSettings(cookie, action string, values url.Values) resp {
	values.Set("csrf", manageToken(cookie))
	return h.do("POST", "/_vela/"+action, "", strings.NewReader(values.Encode()), "Cookie", cookie, "Content-Type", "application/x-www-form-urlencoded", "Sec-Fetch-Site", "same-origin")
}

func TestManageVisibility(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	file := h.upload("docs/a", "a", api.HeaderVisibility, "public")
	h.upload("docs/b", "b", api.HeaderVisibility, "private")
	form := h.as(cookie, "GET", "/_vela/visibility?path=docs/a")
	if !bytes.Contains(form.body, []byte(`value="public" checked`)) || !bytes.Contains(form.body, []byte(`name="selected" value="docs/a"`)) {
		t.Fatal("missing file selection")
	}
	mixed := h.submitSettings(cookie, "bulk", url.Values{"action": {"visibility"}, "selected": {"docs/a", "docs/b"}})
	expectStatus(t, mixed, 200)
	if bytes.Contains(mixed.body, []byte(" checked")) || !bytes.Contains(mixed.body, []byte(" required")) {
		t.Fatal("mixed selection")
	}
	dir := h.as(cookie, "GET", "/_vela/visibility?path=docs/")
	count := bytes.Index(dir.body, []byte("Changes 2 files. Files added later are not affected."))
	if count < 0 || count > bytes.Index(dir.body, []byte("button-primary")) {
		t.Fatal("missing count before submit")
	}
	expectStatus(t, h.do("GET", "/docs/a", "", nil), 200)
	var link api.Link
	h.admin("POST", api.RouteLinks, `{"path":"docs/a","ttl":"1h"}`).json(t, &link)
	u, err := url.Parse(*link.URL)
	if err != nil {
		t.Fatal(err)
	}
	values := url.Values{"selected": {"docs/a"}, "apply": {"1"}, "id": {file.ID}, "revision": {fmt.Sprint(file.Revision)}, "visibility": {"private"}}
	expectStatus(t, h.submitSettings(cookie, "visibility", values), 303)
	expectStatus(t, h.do("GET", "/docs/a", "", nil), 404)
	expectStatus(t, h.do("GET", u.RequestURI(), "", nil), 200)
	expectStatus(t, h.submitSettings(cookie, "visibility", values), 412)
	snapshot := regexp.MustCompile(`name="selection_version" value="([^"]+)"`)
	directory := url.Values{"selected": {"docs/"}, "apply": {"1"}, "visibility": {"public"}}
	if match := snapshot.FindSubmatch(dir.body); match != nil {
		directory.Set("selection_version", string(match[1]))
	}
	h.upload("docs/new", "private", api.HeaderVisibility, "private")
	stale := h.submitSettings(cookie, "visibility", directory)
	expectStatus(t, stale, 412)
	expectStatus(t, h.do("GET", "/docs/new", "", nil), 404)
	expectStatus(t, h.do("GET", "/docs/b", "", nil), 404)
	directory.Del("selection_version")
	expectStatus(t, h.submitSettings(cookie, "visibility", directory), 422)
	match := snapshot.FindSubmatch(stale.body)
	if match == nil {
		t.Fatal("missing refreshed selection")
	}
	directory.Set("selection_version", string(match[1]))
	directory.Set("visibility", "unlisted")
	expectStatus(t, h.submitSettings(cookie, "visibility", directory), 303)
	expectStatus(t, h.do("GET", "/docs/b", "", nil), 200)
}

func TestManageVisibilityAfterOverwrite(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	before := h.upload("docs/a", "first", api.HeaderVisibility, "private")
	form := h.as(cookie, "GET", "/_vela/visibility?path=docs/")
	version := regexp.MustCompile(`name="selection_version" value="([^"]+)"`).FindSubmatch(form.body)
	if version == nil {
		t.Fatal("missing selection version")
	}
	after := h.upload("docs/a", "replacement", "If-Match", `"r1"`)
	if after.ID != before.ID || after.Revision <= before.Revision {
		t.Fatal("expected an in-place overwrite")
	}
	values := url.Values{"selected": {"docs/"}, "apply": {"1"}, "visibility": {"public"}, "selection_version": {string(version[1])}}
	expectStatus(t, h.submitSettings(cookie, "visibility", values), 412)
	expectStatus(t, h.do("GET", "/docs/a", "", nil), 404)
}
