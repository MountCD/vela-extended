//go:build e2e

package e2e

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"go.xchunk.org/vela/api"
	velaclient "go.xchunk.org/vela/client"
	"go.xchunk.org/vela/internal/server"
	"go.xchunk.org/vela/internal/testutil"
)

// TestWebSignInThroughNginx checks that web sign-in decisions made in Go
// survive the reference nginx configuration in accel mode: every header
// exactly once, nothing internal leaking, and no credential in any log.
func TestWebSignInThroughNginx(t *testing.T) {
	ts, n, c := setup(t, testutil.WithServerOptions(func(o *server.Options) { o.WebAuth = true }))
	page := "<script>fetch('/priv.txt')</script>"
	if _, _, err := c.Upload(t.Context(), "page.html", strings.NewReader(page), velaclient.UploadOptions{
		Size: int64(len(page)), ContentType: "text/html; charset=utf-8", Visibility: api.Public,
	}); err != nil {
		t.Fatal(err)
	}
	upload(t, c, "pub.txt", "public", api.Public, "")
	upload(t, c, "priv.txt", "private", api.Private, "")
	sandbox := "sandbox allow-scripts allow-forms allow-popups allow-modals allow-downloads"
	once := func(what string, r response, names ...string) {
		t.Helper()
		for _, name := range names {
			if got := len(r.header.Values(name)); got != 1 {
				t.Errorf("%s: %s appears %d times: %v", what, name, got, r.header.Values(name))
			}
		}
	}

	r := n.get("GET", n.https+"/page.html")
	if r.status != 200 {
		t.Fatal(r.status)
	}
	expectHeaders(t, "anonymous html", r, map[string]string{
		"Vary": "Cookie", "Content-Security-Policy": sandbox, "Cache-Control": "public, max-age=300", "Referrer-Policy": "same-origin",
	})
	once("anonymous html", r, "Vary", "Content-Security-Policy", "Cache-Control", "Referrer-Policy")
	r = n.get("GET", n.https+"/pub.txt")
	expectHeaders(t, "anonymous text", r, map[string]string{"Vary": "Cookie", "Content-Security-Policy": "", "Cache-Control": "public, max-age=300"})
	r = n.get("GET", n.https+"/priv.txt")
	if r.status != 404 {
		t.Fatalf("anonymous private file: %d", r.status)
	}

	// Sign in through the proxy; the key never appears in a URL.
	form := url.Values{"key": {ts.AdminKey}}.Encode()
	r = n.get("POST", n.https+"/_vela/login?next=%2Fpriv.txt", "Content-Type", "application/x-www-form-urlencoded", "Sec-Fetch-Site", "same-origin", form)
	if r.status != 303 || r.header.Get("Location") != "/priv.txt" {
		t.Fatalf("sign-in: %d %v", r.status, r.header)
	}
	cookies := (&http.Response{Header: r.header}).Cookies()
	if len(cookies) != 1 || cookies[0].Name != "__Host-vela_session" || !cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatalf("session cookie = %v", r.header.Values("Set-Cookie"))
	}
	cookie := cookies[0].Name + "=" + cookies[0].Value

	r = n.get("GET", n.https+"/priv.txt", "Cookie", cookie)
	if r.status != 200 || r.body != "private" {
		t.Fatalf("signed-in private file: %d %q", r.status, r.body)
	}
	expectHeaders(t, "signed-in file", r, map[string]string{"Cache-Control": "private, no-store", "Vary": "Cookie"})
	once("signed-in file", r, "Cache-Control", "Vary", "X-Content-Type-Options", "Strict-Transport-Security")
	r = n.get("GET", n.https+"/", "Cookie", cookie)
	expectHeaders(t, "signed-in index", r, map[string]string{"Cache-Control": "private, no-store", "Vary": "Cookie", "Referrer-Policy": "same-origin"})
	once("signed-in index", r, "Content-Security-Policy", "X-Content-Type-Options", "Strict-Transport-Security")
	if !strings.Contains(r.header.Get("Content-Security-Policy"), "form-action 'self'") || !strings.Contains(r.body, "priv.txt") {
		t.Fatalf("signed-in index: %v", r.header)
	}

	// Keys in URLs are ignored and, like every query, never logged.
	n.get("GET", n.https+"/?token=SECRETtoken")
	n.get("GET", n.https+"/_vela/login?key=SECRETkey")
	r = n.get("POST", n.https+"/_vela/logout?next=%2F", "Cookie", cookie, "Sec-Fetch-Site", "same-origin", "")
	if r.status != 303 {
		t.Fatalf("sign-out: %d", r.status)
	}
	if r := n.get("GET", n.https+"/priv.txt", "Cookie", cookie); r.status != 404 {
		t.Fatalf("private file after sign-out: %d", r.status)
	}
	logs := n.logs()
	for _, secret := range []string{"SECRETtoken", "SECRETkey", ts.AdminKey, cookies[0].Value} {
		if strings.Contains(logs, secret) {
			t.Errorf("a log contains %q", secret)
		}
	}
	if !strings.Contains(logs, "POST /_vela/login") {
		t.Errorf("sign-in not logged, so the test proves nothing:\n%s", logs)
	}
}

func TestWebUploadThroughNginx(t *testing.T) {
	var logs bytes.Buffer
	ts, n, _ := setup(t, testutil.WithLogOutput(&logs), testutil.WithServerOptions(func(o *server.Options) { o.WebAuth = true; o.WebWrite = true }))
	login := n.get("POST", n.https+"/_vela/login", "Content-Type", "application/x-www-form-urlencoded", "Sec-Fetch-Site", "same-origin", url.Values{"key": {ts.AdminKey}}.Encode())
	cookies := (&http.Response{Header: login.header}).Cookies()
	if login.status != 303 || len(cookies) != 1 {
		t.Fatalf("login: %d", login.status)
	}
	cookie := cookies[0].Name + "=" + cookies[0].Value
	form := n.get("GET", n.https+"/_vela/upload?directory=docs%2F&probe=QUERY_MARKER", "Cookie", cookie)
	token := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(form.body)
	if form.status != 200 || len(token) != 2 {
		t.Fatalf("form: %d", form.status)
	}
	var body strings.Builder
	writer := multipart.NewWriter(&body)
	for _, field := range [][2]string{{"csrf", token[1]}, {"directory", "docs/"}, {"visibility", "private"}} {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			t.Fatal(err)
		}
	}
	const name = "body-only-name.txt"
	file, err := writer.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	content := strings.Repeat("a", 5<<20)
	if _, err := file.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	result := n.get("POST", n.https+"/_vela/upload?probe=QUERY_MARKER", "Cookie", cookie, "Sec-Fetch-Site", "same-origin", "Content-Type", writer.FormDataContentType(), body.String())
	if result.status != 303 {
		t.Fatalf("upload: %d", result.status)
	}
	// The filename becomes a legitimate request path only on the later download.
	beforeDownload := n.logs() + logs.String()
	if strings.Contains(beforeDownload, name) || !strings.Contains(beforeDownload, "POST /_vela/upload") {
		t.Fatal("unexpected upload log")
	}
	path := n.https + "/docs/" + name
	signed := n.get("GET", path, "Cookie", cookie)
	anonymous := n.get("GET", path)
	if signed.status != 200 || signed.body != content || anonymous.status != 404 {
		t.Fatalf("download: %d, %d bytes, anonymous %d", signed.status, len(signed.body), anonymous.status)
	}
	for _, r := range []response{form, result, signed, anonymous} {
		for _, key := range []string{"X-Content-Type-Options", "Strict-Transport-Security", "Cache-Control", "Vary"} {
			if len(r.header.Values(key)) != 1 {
				t.Errorf("%d: %s: %v", r.status, key, r.header.Values(key))
			}
		}
	}
	allLogs := n.logs() + logs.String()
	for _, value := range []string{"QUERY_MARKER", token[1], cookies[0].Value, ts.AdminKey} {
		if strings.Contains(allLogs, value) {
			t.Fatal("sensitive data in logs")
		}
	}
}
