package server_test

import (
	"regexp"
	"strings"
	"testing"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/service"
	"go.xchunk.org/vela/internal/testutil"
)

func TestPageModules(t *testing.T) {
	h := managementHarness(t, testutil.WithServiceOptions(func(o *service.Options) { o.MaxUpload = 12345 }))
	h.upload("a/b/c/note", "one", api.HeaderVisibility, "public")
	h.upload("a/b/c/d/item", "two", api.HeaderVisibility, "public")
	rw := h.session(h.ts.Key(t, "writer", api.ScopeRW, "a/b/"))
	ro := h.session(h.ts.Key(t, "reader", api.ScopeRO, "a/b/"))
	page := func(cookie, path string) string {
		r := h.as(cookie, "GET", path)
		expectStatus(t, r, 200)
		return string(r.body)
	}
	for _, cookie := range []string{"", ro} {
		if html := page(cookie, "/a/b/c/"); strings.Contains(html, " data-") || strings.Contains(html, "<script") {
			t.Error("unexpected script or data attribute")
		}
	}
	html := page(rw, "/a/b/c/")
	for _, attr := range []string{`data-directory="a/b/c/"`, `data-visibility="unlisted"`, `data-max-bytes="12345"`, `data-upload`, `data-path="a/b/c/note"`, `data-path="a/b/c/d/"`, `data-drop="a/b/c/d/"`} {
		if !strings.Contains(html, attr) {
			t.Errorf("missing %s", attr)
		}
	}
	if strings.Count(html, "data-drop=") != 4 || strings.Count(html, `data-drop="a/b/"`) != 2 {
		t.Error("expected the parent row, two writable breadcrumbs and child directory as targets")
	}
	if root := page(rw, "/a/b/"); strings.Count(root, "data-drop=") != 2 || strings.Contains(root, `data-drop="a/"`) || strings.Contains(root, `data-drop=""`) {
		t.Error("target outside prefix")
	}
	for _, query := range []string{"", "?select=1"} {
		html := page(rw, "/a/b/c/"+query)
		for _, name := range []string{"selection", "upload", "drag-drop"} {
			want := name != "selection" || query != ""
			if regexp.MustCompile(`<script type="module" src="/_vela/assets/`+name+`\.js\?v=[^"]+"></script>`).MatchString(html) != want {
				t.Errorf("unexpected module state for %s on %q", name, query)
			}
		}
	}
}
