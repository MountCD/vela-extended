package server_test

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/server"
	"go.xchunk.org/vela/internal/service"
	"go.xchunk.org/vela/internal/testutil"
)

func TestWebManagement(t *testing.T) {
	h := newWebHarness(t, testutil.WithServerOptions(func(o *server.Options) { o.WebAuth = true; o.WebWrite = true; o.InsecureCookie = true }))
	cookie := h.session(h.ts.AdminKey)
	page := h.as(cookie, "GET", "/_vela/directory?path=")
	expectStatus(t, page, 200)
	match := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindSubmatch(page.body)
	if len(match) != 2 {
		t.Fatal("missing form token")
	}
	token := string(match[1])
	post := func(action string, values url.Values) resp {
		return h.do("POST", "/_vela/"+action, "", strings.NewReader(values.Encode()), "Cookie", cookie, "Content-Type", "application/x-www-form-urlencoded", "Sec-Fetch-Site", "same-origin")
	}
	expectStatus(t, post("directory/new", url.Values{"name": {"docs"}, "csrf": {"bad"}}), 403)
	invalid := post("directory/new", url.Values{"name": {"../bad"}, "csrf": {token}})
	expectStatus(t, invalid, 422)
	if !bytes.Contains(invalid.body, []byte(`value="../bad"`)) {
		t.Fatal("lost submitted directory name")
	}
	checkFieldError(t, invalid, "name", "Use a name without slashes, control characters or a leading reserved word.")
	folder := post("directory/new", url.Values{"name": {"docs"}, "csrf": {token}})
	expectStatus(t, folder, 303)
	expectStatus(t, h.as(cookie, "GET", folder.header.Get("Location")), 200)
	var data bytes.Buffer
	writer := multipart.NewWriter(&data)
	for name, value := range map[string]string{"csrf": token, "directory": "docs/", "visibility": "private"} {
		if err := writer.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	file, err := writer.CreateFormFile("file", "note.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	upload := h.do("POST", "/_vela/upload", "", &data, "Content-Type", writer.FormDataContentType(), "Cookie", cookie, "Sec-Fetch-Site", "same-origin")
	expectStatus(t, upload, 303)
	expectStatus(t, h.as(cookie, "GET", "/docs/note.txt"), 200)
	expectStatus(t, h.as("", "GET", "/docs/note.txt"), 404)
	removed := post("trash/delete", url.Values{"path": {"docs/"}, "csrf": {token}})
	expectStatus(t, removed, 303)
	loc, err := url.Parse(removed.header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	expectStatus(t, post("trash/restore", url.Values{"id": {loc.Query().Get("undo")}, "csrf": {token}}), 303)
	expectStatus(t, h.as(cookie, "GET", "/docs/note.txt"), 200)
}

func TestWebUploadCanonicalPath(t *testing.T) {
	h := managementHarness(t)
	const name = "cafe\u0301.txt"
	r := h.manageUpload(h.session(h.ts.AdminKey), "application/json", "docs/", name, name)
	expectStatus(t, r, 200)
	var result struct {
		Results []struct {
			Name, Path, Code string
			Success          bool
		}
	}
	r.json(t, &result)
	items := result.Results
	if len(items) != 2 || !items[0].Success || items[0].Name != name || items[0].Path != "docs/café.txt" {
		t.Fatalf("unexpected upload results: %s", r.body)
	}
	if items[1].Success || items[1].Code != "exists" || items[1].Name != name || items[1].Path != "docs/"+name {
		t.Fatalf("unexpected duplicate result: %s", r.body)
	}
}

func TestWebUploadContinuesAfterSymlink(t *testing.T) {
	for _, accept := range []string{"application/json", "text/html"} {
		t.Run(accept, func(t *testing.T) {
			h := managementHarness(t)
			cookie := h.session(h.ts.AdminKey)
			h.upload("target", "original")
			h.symlink(`{"source":"target","path":"docs/link"}`)
			r := h.manageUpload(cookie, accept, "docs/", "link", "next")
			expectStatus(t, r, 200)
			const message = "A file with this name already exists."
			if accept == "application/json" {
				var result struct {
					Results []struct {
						Path, Code, Error string
						Success           bool
					}
				}
				r.json(t, &result)
				items := result.Results
				if len(items) != 2 || items[0].Path != "docs/link" || items[0].Success || items[0].Code != "exists" || items[0].Error != message || !items[1].Success || items[1].Path != "docs/next" {
					t.Fatalf("unexpected results: %s", r.body)
				}
			} else if !bytes.Contains(r.body, []byte(message)) || !bytes.Contains(r.body, []byte("1 of 2 files were not uploaded.")) || !bytes.Contains(r.body, []byte("next")) {
				t.Fatalf("unexpected results: %s", r.body)
			}
			if string(h.as(cookie, "GET", "/docs/link").body) != "original" || string(h.as(cookie, "GET", "/docs/next").body) != "new" {
				t.Fatal("changed the link or skipped the next file")
			}
		})
	}
}

func (h *harness) manageUpload(cookie, accept, directory string, names ...string) resp {
	t := h.t
	t.Helper()
	var data bytes.Buffer
	writer := multipart.NewWriter(&data)
	for name, value := range map[string]string{"csrf": manageToken(cookie), "directory": directory, "visibility": "private"} {
		if err := writer.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range names {
		part, err := writer.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte("new")); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return h.do("POST", "/_vela/upload", "", &data, "Content-Type", writer.FormDataContentType(), "Cookie", cookie, "Sec-Fetch-Site", "same-origin", "Accept", accept)
}

func TestWebUploadHidesOutsideConflict(t *testing.T) {
	h := managementHarness(t)
	h.upload("docs", "private")
	key := h.ts.Key(t, "scoped", api.ScopeRW, "docs/team/")
	cookie := h.session(key)
	hidden := h.manageUpload(cookie, "text/html", "docs/team/", "note")
	missing := h.manageUpload(cookie, "text/html", "other/", "note")
	expectStatus(t, hidden, 404)
	expectStatus(t, missing, 404)
	if !bytes.Equal(hidden.body, missing.body) {
		t.Fatal("hidden ancestor differs from inaccessible destination")
	}
	result := h.manageUpload(cookie, "application/json", "docs/team/", "note")
	expectStatus(t, result, 200)
	if !bytes.Contains(result.body, []byte(`"code":"conflict"`)) || bytes.Contains(result.body, []byte(`"docs"`)) {
		t.Fatalf("unexpected conflict: %s", result.body)
	}
	rest := h.do("PUT", api.ContentRoute("docs/team/note"), key, strings.NewReader("new"))
	expectStatus(t, rest, 409)
	if !bytes.Contains(rest.body, []byte(`"conflicting_path":"docs"`)) {
		t.Fatalf("missing REST detail: %s", rest.body)
	}
}

func TestWebTrashPagination(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	for i := range 250 {
		path := fmt.Sprintf("note-%03d", i)
		h.upload(path, "private")
		if _, err := h.ts.Service.TrashBatch(t.Context(), service.Principal{Scope: api.ScopeAdmin}, []string{path}); err != nil {
			t.Fatal(err)
		}
	}
	const trash = "/_vela/trash"
	next := regexp.MustCompile(`href="(/_vela/trash\?before=\d+)">Next</a>`)
	route := trash
	for i, size := range []int{100, 100, 50} {
		page := h.as(cookie, "GET", route)
		expectStatus(t, page, 200)
		if bytes.Count(page.body, []byte(">Restore</a>")) != size || bytes.Contains(page.body, []byte(`href="/_vela/trash">Previous</a>`)) != (i > 0) {
			t.Fatalf("wrong page %d", i)
		}
		for j := range 250 {
			want := j >= max(0, 150-100*i) && j < 250-100*i
			if bytes.Contains(page.body, []byte(fmt.Sprintf("note-%03d", j))) != want {
				t.Fatalf("wrong item %d on page %d", j, i)
			}
		}
		match := next.FindSubmatch(page.body)
		if i == 2 {
			if match != nil {
				t.Fatal("unexpected next page")
			}
		} else {
			if match == nil {
				t.Fatal("missing next page")
			}
			route = string(match[1])
		}
	}
}

func TestMetadataRetryPreservesRevision(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	original := h.upload("note", "text")
	const route = "/_vela/metadata"
	revision := regexp.MustCompile(`name="revision" value="([0-9]+)"`)
	readRevision := func(page resp) string {
		t.Helper()
		match := revision.FindSubmatch(page.body)
		if len(match) != 2 {
			t.Fatal("missing revision")
		}
		return string(match[1])
	}
	form := h.as(cookie, "GET", route+"?path=note")
	expectStatus(t, form, 200)
	values := url.Values{
		"csrf": {manageToken(cookie)}, "apply": {"1"}, "path": {"note"},
		"revision": {readRevision(form)}, "title": {"Draft"}, "expires_at": {"invalid"},
	}
	admin := service.Principal{Scope: api.ScopeAdmin}
	updated, err := h.ts.Service.Patch(t.Context(), admin, "note", api.ObjectPatch{Title: api.Some("Concurrent edit")}, original.Revision)
	if err != nil {
		t.Fatal(err)
	}
	post := func() resp {
		return h.do("POST", route, "", strings.NewReader(values.Encode()), "Cookie", cookie, "Content-Type", "application/x-www-form-urlencoded", "Sec-Fetch-Site", "same-origin")
	}
	invalid := post()
	expectStatus(t, invalid, 422)
	if !bytes.Contains(invalid.body, []byte(`value="Draft"`)) {
		t.Fatal("missing draft")
	}
	checkFieldError(t, invalid, "expires_at", "Invalid expiry.")
	values.Set("revision", readRevision(invalid))
	values.Set("expires_at", "")
	stale := post()
	expectStatus(t, stale, 412)
	if readRevision(stale) != fmt.Sprint(updated.Revision) || !bytes.Contains(stale.body, []byte(`value="Concurrent edit"`)) {
		t.Fatal("precondition failure did not show current values")
	}
	stored, err := h.ts.Service.Stat(t.Context(), admin, "note")
	if err != nil || stored.Title != updated.Title || stored.Revision != updated.Revision {
		t.Fatalf("concurrent edit was lost: %+v, %v", stored, err)
	}
}

func checkFieldError(t *testing.T, page resp, name, message string) {
	t.Helper()
	input := regexp.MustCompile(`<(input|textarea) [^>]*name="` + name + `"[^>]*>`).Find(page.body)
	for _, attr := range []string{`autofocus`, `aria-invalid="true"`, `aria-describedby="` + name + `-message"`} {
		if !bytes.Contains(input, []byte(attr)) {
			t.Fatalf("missing %s on %s", attr, name)
		}
	}
	if !bytes.Contains(page.body, []byte(`id="`+name+`-message">`+message+`</small>`)) || bytes.Contains(page.body, []byte(`role="alert"`)) {
		t.Fatalf("expected a field error for %s", name)
	}
}

func TestManagementTextFieldErrors(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	object := h.upload("docs/note", "text")
	for _, route := range []struct {
		action, path, revision string
	}{
		{"metadata", "docs/note", fmt.Sprint(object.Revision)},
		{"directory/edit", "docs/", "0"},
	} {
		for _, field := range []struct {
			name  string
			limit int
		}{
			{"title", api.MaxTitleRunes},
			{"description", api.MaxDescriptionRunes},
		} {
			t.Run(route.action+"/"+field.name, func(t *testing.T) {
				values := url.Values{
					"csrf": {manageToken(cookie)}, "apply": {"1"}, "path": {route.path},
					"revision": {route.revision}, "index": {"inherit"}, "noindex": {"inherit"},
					field.name: {strings.Repeat("x", field.limit+1)},
				}
				page := h.do("POST", "/_vela/"+route.action, "", strings.NewReader(values.Encode()), "Cookie", cookie, "Content-Type", "application/x-www-form-urlencoded", "Sec-Fetch-Site", "same-origin")
				expectStatus(t, page, 422)
				message := fmt.Sprintf("%s is %d characters long (max %d).", strings.ToUpper(field.name[:1])+field.name[1:], field.limit+1, field.limit)
				checkFieldError(t, page, field.name, message)
			})
		}
	}
}

func TestMetadataFieldErrors(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	object := h.upload("note", "text")
	for _, tc := range []struct{ name, value, message string }{
		{"expires_at", "2000-01-01T00:00:00Z", "Expires_at must be in the future."},
		{"tags", "bad tag", "Tag &#34;bad tag&#34; contains &#39; &#39; (allowed: a-z, 0-9, &#39;-&#39;, &#39;_&#39;, &#39;.&#39;)."},
		{"content_type", "pdf", "Invalid content type &#34;pdf&#34;: missing subtype."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := url.Values{
				"csrf": {manageToken(cookie)}, "apply": {"1"}, "path": {"note"},
				"revision": {fmt.Sprint(object.Revision)}, tc.name: {tc.value},
			}
			page := h.do("POST", "/_vela/metadata", "", strings.NewReader(values.Encode()), "Cookie", cookie, "Content-Type", "application/x-www-form-urlencoded", "Sec-Fetch-Site", "same-origin")
			expectStatus(t, page, 422)
			checkFieldError(t, page, tc.name, tc.message)
		})
	}
}

func TestVirtualDirectories(t *testing.T) {
	h := managementHarness(t)
	admin := h.session(h.ts.AdminKey)
	scoped := h.session(h.ts.Key(t, "empty", api.ScopeRW, "empty/"))
	const route = "/_vela/directory?path="
	checkEmpty := func(cookie, path string) string {
		t.Helper()
		page := h.as(cookie, "GET", route+path)
		expectStatus(t, page, 200)
		if !bytes.Contains(page.body, []byte("This directory is empty. It is kept once it holds a file.")) {
			t.Fatal("missing empty directory message")
		}
		return string(page.body)
	}
	scopedPage := checkEmpty(scoped, "empty/")
	for _, link := range []string{`href="/">`, `href="/" title="Parent directory"`} {
		if !strings.Contains(scopedPage, link) {
			t.Errorf("missing %s", link)
		}
	}
	expectStatus(t, h.as(scoped, "GET", "/"), 200)
	expectStatus(t, h.as(scoped, "GET", route), 404)
	expectStatus(t, h.as(scoped, "GET", route+"other/"), 404)
	h.upload("a/note", "private")
	checkEmpty(admin, "a/note/")
	page := checkEmpty(admin, "a/b/c/")
	for _, link := range []string{`href="/a/" data-drop="a/">a</a>`, `href="/_vela/directory?path=a%2Fb%2F" data-drop="a/b/">b</a>`, `href="/_vela/directory?path=a%2Fb%2F" title="Parent directory"`, `href="/_vela/directory?path=a%2Fb%2Fc%2F" data-drop="a/b/c/">c</a>`} {
		if !strings.Contains(page, link) {
			t.Errorf("missing %s", link)
		}
	}
	h.upload("a/b/c/file", "private")
	redirect := h.as(admin, "GET", route+"a/b/c/&result=trashed&undo=abc&extra=ignored&select=1&all=1&n=2")
	expectStatus(t, redirect, 303)
	if got := redirect.header.Get("Location"); got != "/a/b/c/?all=1&n=2&result=trashed&select=1&undo=abc" {
		t.Errorf("redirect: %s", got)
	}
}

func TestNewDirectory(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	const route = "/_vela/directory/new"
	h.upload("file", "private")
	h.upload("existing/note", "private")
	form := h.as(cookie, "GET", route+"?directory=docs/")
	expectStatus(t, form, 200)
	for _, text := range []string{`name="directory" value="docs/"`, `>Name</label>`, `>Create directory</button>`} {
		if !bytes.Contains(form.body, []byte(text)) {
			t.Errorf("missing %s", text)
		}
	}
	for _, tc := range []struct {
		directory, name, want string
		status                int
	}{
		{"", "docs", "docs/", 303}, {"", "U\u0308ni\u0308code", "Ünïcode/", 303}, {"docs/", "api", "docs/api/", 303},
		{"", "a/b", "", 422}, {"", "..", "", 422}, {"", ".", "", 422}, {"", "", "", 422}, {"", strings.Repeat("x", 256), "", 422}, {"", "api", "", 422},
		{"", "file", "A file with this name already exists.", 409}, {"", "existing", "A directory with this name already exists.", 409},
	} {
		values := url.Values{"csrf": {manageToken(cookie)}, "directory": {tc.directory}, "name": {tc.name}}
		result := h.do("POST", route, "", strings.NewReader(values.Encode()), "Cookie", cookie, "Content-Type", "application/x-www-form-urlencoded", "Sec-Fetch-Site", "same-origin")
		expectStatus(t, result, tc.status)
		if tc.status == 303 {
			if got := result.header.Get("Location"); got != "/_vela/directory?path="+url.QueryEscape(tc.want) {
				t.Errorf("redirect %q", got)
			}
		} else if tc.want != "" && !bytes.Contains(result.body, []byte(tc.want)) {
			t.Errorf("missing %q", tc.want)
		}
	}
}

func TestWebTrashRestore(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	h.upload("docs/a", "a")
	h.upload("docs/b", "b")
	removed := h.postManagement(cookie, "bulk", url.Values{"action": {"trash"}, "selected": {"docs/a", "docs/b"}})
	expectStatus(t, removed, 303)
	location, err := url.Parse(removed.header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	id := location.Query().Get("undo")
	for _, key := range []string{h.ts.Key(t, "other", api.ScopeRW, "other/"), h.ts.AdminKey} {
		path := "/other/?result=trashed&undo=" + id
		if key == h.ts.AdminKey {
			path = "/?result=trashed&undo=bad"
		}
		if bytes.Contains(h.as(h.session(key), "GET", path).body, []byte(">Undo<")) {
			t.Fatal("invalid undo")
		}
	}
	page := h.as(cookie, "GET", "/_vela/trash")
	if !bytes.Contains(page.body, []byte("2 selected entries")) || !bytes.Contains(page.body, []byte("docs/")) {
		t.Fatal("missing group")
	}
	h.upload("new/b", "conflict")
	values := url.Values{"id": {id}, "directory": {"new/"}}
	conflict := h.postManagement(cookie, "trash/restore", values)
	expectStatus(t, conflict, 409)
	if !bytes.Contains(conflict.body, []byte("Something already exists at new/b. Choose another directory.")) || !bytes.Contains(conflict.body, []byte(`value="new/"`)) {
		t.Fatal("lost conflict")
	}
	expectStatus(t, h.as(cookie, "GET", "/new/a"), 404)
	values.Set("directory", "elsewhere/")
	restored := h.postManagement(cookie, "trash/restore", values)
	expectStatus(t, restored, 303)
	if !strings.Contains(restored.header.Get("Location"), "n=2") {
		t.Fatal("missing count")
	}
	expectStatus(t, h.as(cookie, "GET", "/elsewhere/a"), 200)
}

func TestWebTrashRemainingMembers(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	admin := service.Principal{Scope: api.ScopeAdmin}
	svc := h.ts.Service
	ctx := t.Context()
	for _, path := range []string{"docs/first", "docs/second", "docs/third", "docs/fourth", "legacy/file", "folder/file"} {
		h.upload(path, "data")
	}
	expiry := h.ts.Clock.Now().Add(time.Hour)
	obj, err := svc.Stat(ctx, admin, "docs/third")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Patch(ctx, admin, obj.Path, api.ObjectPatch{ExpiresAt: api.Some(expiry)}, obj.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Delete(ctx, admin, service.DeleteParams{Path: "legacy/file"}); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.TrashBatch(ctx, admin, []string{"folder/"}); err != nil {
		t.Fatal(err)
	}
	group, err := svc.TrashBatch(ctx, admin, []string{"docs/first", "docs/second", "docs/third", "docs/fourth"})
	if err != nil {
		t.Fatal(err)
	}
	list, err := svc.ListTrash(ctx, admin, service.TrashParams{Prefix: "docs/", Limit: 10})
	if err != nil || len(list.Entries) != 4 {
		t.Fatalf("list: %+v %v", list, err)
	}
	for _, entry := range list.Entries {
		switch entry.OriginalPath {
		case "docs/first":
			_, err = svc.Restore(ctx, admin, entry.ID, api.RestoreRequest{})
		case "docs/second":
			err = svc.PurgeTrashEntry(ctx, admin, entry.ID)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	h.ts.Clock.Advance(2 * time.Hour)
	page := h.as(cookie, "GET", "/_vela/trash")
	for _, text := range []string{"<td>folder/</td><td>/</td>", "<td>file</td><td>/legacy/</td>", "<td>2 selected entries</td><td>/docs/</td>"} {
		if !strings.Contains(string(page.body), text) {
			t.Errorf("missing %s", text)
		}
	}
	restored := h.postManagement(cookie, "trash/restore", url.Values{"id": {group.ID}})
	expectStatus(t, restored, 303)
	if !strings.Contains(restored.header.Get("Location"), "n=2") {
		t.Fatal("wrong remaining count")
	}
	expectStatus(t, h.as(cookie, "GET", "/docs/second"), 404)
	for _, path := range []string{"docs/third", "docs/fourth"} {
		obj, err = svc.Stat(ctx, admin, path)
		if err != nil || obj.ExpiresAt != nil {
			t.Fatalf("restored: %+v %v", obj, err)
		}
	}
}

func TestTrashDirectoryOutsidePrefix(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.Key(t, "team", api.ScopeRW, "archive/team/"))
	h.upload("archive/team/note", "data")
	group, err := h.ts.Service.TrashBatch(t.Context(), service.Principal{Scope: api.ScopeAdmin}, []string{"archive/"})
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"/_vela/trash", "/_vela/trash/restore?id=" + group.ID} {
		page := h.as(cookie, "GET", route)
		expectStatus(t, page, 200)
		if bytes.Contains(page.body, []byte(">archive/")) || !bytes.Contains(page.body, []byte(">Directory")) {
			t.Errorf("unexpected group name on %s", route)
		}
	}
	restored := h.postManagement(cookie, "trash/restore", url.Values{"id": {group.ID}})
	expectStatus(t, restored, 303)
	expectStatus(t, h.as(cookie, "GET", "/archive/team/note"), 200)
}
