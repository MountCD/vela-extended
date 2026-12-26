package server_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"mime/multipart"
	"net/url"
	"strings"
	"sync"
	"testing"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/server"
	"go.xchunk.org/vela/internal/testutil"
)

func managementHarness(t *testing.T, opts ...testutil.Option) *harness {
	t.Helper()
	return newWebHarness(t, append(opts, testutil.WithServerOptions(func(o *server.Options) { o.WebAuth, o.InsecureCookie, o.WebWrite = true, true, true }))...)
}
func manageToken(cookie string) string {
	_, value, _ := strings.Cut(cookie, "=")
	sum := sha256.Sum256([]byte("vela-web-csrf:" + value))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
func TestManagePipeline(t *testing.T) {
	h := managementHarness(t)
	off := newWebHarness(t)
	admin := h.session(h.ts.AdminKey)
	other := manageToken(h.session(h.ts.AdminKey))
	ro := h.session(h.ts.Key(t, "reader", api.ScopeRO, ""))
	h.upload("sample", "original")
	const both = "GET, HEAD, POST"
	for _, route := range []struct {
		name, allow string
		limit       int
	}{
		{"directory", "GET, HEAD", 0},
		{"directory/new", both, 64 << 10},
		{"directory/edit", both, 64 << 10},
		{"upload", both, 0},
		{"rename", both, 64 << 10},
		{"move", both, 4 << 20},
		{"metadata", both, 4 << 20},
		{"visibility", both, 4 << 20},
		{"bulk", "POST", 4 << 20},
		{"trash", "GET, HEAD", 0},
		{"trash/delete", "POST", 4 << 20},
		{"trash/restore", both, 64 << 10},
	} {
		t.Run(route.name, func(t *testing.T) {
			path := "/_vela/" + route.name
			check := func(r resp, status int, title string) {
				t.Helper()
				if r.status != status || !bytes.Contains(r.body, []byte("<h1>"+title+"</h1>")) || r.header.Get("Cache-Control") != "private, no-store" || r.header.Get("Vary") != "Cookie" || r.header.Get("Content-Security-Policy") != sessionCSP || r.header.Get("Referrer-Policy") != "same-origin" {
					t.Fatalf("want %d %s, got %d %v %.160s", status, title, r.status, r.header, r.body)
				}
				if status == 405 && r.header.Get("Allow") != route.allow {
					t.Fatal(r.header)
				}
			}
			check(off.as("", "POST", path), 404, "Not found")
			for _, cookie := range []string{"", ro} {
				check(h.as(cookie, "PUT", path), 404, "Not found")
			}
			check(h.as(admin, "PUT", path), 405, "Method not allowed")
			if route.allow == "POST" {
				check(h.as(admin, "GET", path), 405, "Method not allowed")
			} else {
				get := h.as(admin, "GET", path)
				head := h.as(admin, "HEAD", path)
				if head.status != get.status || len(head.body) != 0 {
					t.Fatal("HEAD differs from GET")
				}
			}
			if route.allow == "GET, HEAD" {
				check(h.as(admin, "POST", path), 405, "Method not allowed")
				return
			}
			for _, headers := range [][]string{{"Sec-Fetch-Site", "cross-site"},
				{"Origin", "https://foreign.example.org"}, nil} {
				check(h.as(admin, "POST", path, headers...), 403, "Forbidden")
			}
			post := func(body, ct string) resp {
				return h.do("POST", path, "", strings.NewReader(body), "Cookie", admin, "Sec-Fetch-Site", "same-origin", "Content-Type", ct)
			}
			const form = "application/x-www-form-urlencoded"
			for _, token := range []string{"", "wrong", other} {
				values := url.Values{"selected": {"sample"}, "action": {"trash"}}
				if token != "" {
					values.Set("csrf", token)
				}
				if route.name != "upload" {
					check(post(values.Encode(), form), 403, "Forbidden")
					continue
				}
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				if token != "" {
					if err := writer.WriteField("csrf", token); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := writer.CreateFormFile("file", "new.txt"); err != nil {
					t.Fatal(err)
				}
				if err := writer.Close(); err != nil {
					t.Fatal(err)
				}
				check(post(buf.String(), writer.FormDataContentType()), 403, "Forbidden")
			}
			if route.limit > 0 {
				check(post(strings.Repeat("x", route.limit+1), form), 413, "Too large")
			}
			check(post("csrf=%", form), 400, "Bad request")
		})
	}
	expectStatus(t, h.admin("GET", api.ContentRoute("new.txt"), ""), 404)
	if got := h.admin("GET", api.ContentRoute("sample"), ""); string(got.body) != "original" {
		t.Fatal("sample changed")
	}
}
func TestManageOrder(t *testing.T) {
	h := managementHarness(t)
	r := h.do("POST", "/_vela/rename", "", strings.NewReader(strings.Repeat("x", 65537)), "Cookie", h.session(h.ts.AdminKey), "Sec-Fetch-Site", "cross-site")
	expectStatus(t, r, 403)
}
func TestManageLargeSelection(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	values := url.Values{"csrf": {manageToken(cookie)}, "action": {"move"}}
	for i := range 1000 {
		values.Add("selected", fmt.Sprintf("%01000d", i))
	}
	r := h.do("POST", "/_vela/bulk", "", strings.NewReader(values.Encode()), "Cookie", cookie, "Sec-Fetch-Site", "same-origin", "Content-Type", "application/x-www-form-urlencoded")
	expectStatus(t, r, 200)
	if !bytes.Contains(r.body, []byte(values["selected"][999])) {
		t.Fatal("last selection missing")
	}
}
func TestManageLogs(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	h := managementHarness(t, testutil.WithLogOutput(lockedWriter{&mu, &buf}))
	cookie := h.session(h.ts.AdminKey)
	token := manageToken(cookie)
	h.do("POST", "/_vela/trash/delete?hiddenquery", "", strings.NewReader("csrf="+token+"&selected=hiddenpath"), "Cookie", cookie, "Sec-Fetch-Site", "same-origin", "Content-Type", "application/x-www-form-urlencoded")
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(buf.String(), "route=manage-trash-delete") {
		t.Error("missing route")
	}
	for _, s := range []string{token, "hiddenquery", "hiddenpath"} {
		if strings.Contains(buf.String(), s) {
			t.Error("sensitive value logged")
		}
	}
}

func TestManageMissingAndOutside(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.Key(t, "scoped", api.ScopeRW, "inside/"))
	h.upload("outside/sample", "private")
	for _, action := range []string{"rename", "metadata", "move", "visibility"} {
		path := "/_vela/" + action + "?path="
		missing := h.as(cookie, "GET", path+"inside/missing")
		outside := h.as(cookie, "GET", path+"outside/sample")
		expectStatus(t, missing, 404)
		expectStatus(t, outside, 404)
		if !bytes.Equal(missing.body, outside.body) {
			t.Errorf("%s disclosed path", action)
		}
		for _, key := range []string{"Cache-Control", "Vary", "Content-Security-Policy", "Referrer-Policy", "Content-Type", "Content-Length"} {
			if missing.header.Get(key) != outside.header.Get(key) {
				t.Errorf("%s differs on %s", action, key)
			}
		}
	}
}
