package server_test

import (
	"bytes"
	"mime/multipart"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"go.xchunk.org/vela/internal/server"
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
