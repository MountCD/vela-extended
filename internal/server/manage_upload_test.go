package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/service"
	"go.xchunk.org/vela/internal/testutil"
)

func TestUploadNoticeCount(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	for _, count := range []string{"", "0", "-1", "%2B3", "3.0", "1000001", "999999999999999999999"} {
		page := h.as(cookie, "GET", "/?result=uploaded&n="+count)
		expectStatus(t, page, 200)
		if bytes.Contains(page.body, []byte("Uploaded ")) {
			t.Errorf("unexpected notice for %q", count)
		}
	}
	for count, notice := range map[string]string{"1": "Uploaded 1 file.", "1000000": "Uploaded 1000000 files."} {
		page := h.as(cookie, "GET", "/?result=uploaded&n="+count)
		expectStatus(t, page, 200)
		if !bytes.Contains(page.body, []byte(notice)) {
			t.Errorf("missing notice for %q", count)
		}
	}
}

func TestUploadFormAndResults(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	form := h.as(cookie, "GET", "/_vela/upload?directory=docs/")
	expectStatus(t, form, 200)
	html := string(form.body)
	for _, want := range []string{`name="csrf"`, `type="hidden" name="directory" value="docs/"`, `name="visibility"`, `name="file"`} {
		_, rest, ok := strings.Cut(html, want)
		if !ok {
			t.Fatalf("missing or misplaced %s", want)
		}
		html = rest
	}
	r := h.manageUpload(cookie, "text/html", "docs/", "a", "b", "c")
	expectStatus(t, r, 303)
	if got := r.header.Get("Location"); got != "/_vela/directory?path=docs%2F&result=uploaded&n=3" {
		t.Fatal(got)
	}
	notice := h.as(cookie, "GET", "/docs/?result=uploaded&n=3")
	if !bytes.Contains(notice.body, []byte("Uploaded 3 files.")) {
		t.Fatal("missing upload notice")
	}
	r = h.manageUpload(cookie, "application/json", "docs/", "one", "b", "three")
	expectStatus(t, r, 200)
	for _, name := range []string{"one", "three"} {
		expectStatus(t, h.as(cookie, "GET", "/docs/"+name), 200)
	}
	if !bytes.Contains(r.body, []byte(`"code":"exists"`)) {
		t.Fatal(string(r.body))
	}
	r = h.manageUpload(cookie, "application/json", "docs/", "dir/name", "bad\\name")
	expectStatus(t, r, 200)
	if !bytes.Contains(r.body, []byte(`"path":"docs/name"`)) || !bytes.Contains(r.body, []byte(`"code":"invalid_name"`)) {
		t.Fatal(string(r.body))
	}
	r = h.manageUpload(cookie, "text/html", "docs/", "")
	expectStatus(t, r, 400)
	if !bytes.Contains(r.body, []byte("Select at least one file.")) {
		t.Fatal("missing empty selection message")
	}
}

func TestUploadJSONFailures(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	for _, tc := range []struct {
		cookie, site, code string
		status             int
	}{
		{"", "same-origin", "signed_out", 401}, {cookie, "cross-site", "bad_form", 403}, {cookie, "same-origin", "bad_form", 400},
	} {
		r := h.do("POST", "/_vela/upload", "", strings.NewReader("bad"), "Cookie", tc.cookie, "Sec-Fetch-Site", tc.site, "Accept", "application/json")
		expectStatus(t, r, tc.status)
		if !bytes.Contains(r.body, []byte(`"code":"`+tc.code+`"`)) || !strings.HasPrefix(r.header.Get("Content-Type"), "application/json") {
			t.Fatal(string(r.body))
		}
	}
}

func uploadBody(t *testing.T, cookie string) (*bytes.Buffer, *multipart.Writer) {
	t.Helper()
	buf := new(bytes.Buffer)
	writer := multipart.NewWriter(buf)
	for _, field := range [][2]string{{"csrf", manageToken(cookie)}, {"directory", "docs/"}, {"visibility", "private"}} {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			t.Fatal(err)
		}
	}
	return buf, writer
}

func uploadPart(t *testing.T, writer *multipart.Writer, name, content string) {
	t.Helper()
	part, err := writer.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(part, content); err != nil {
		t.Fatal(err)
	}
}

func TestUploadStreamLimits(t *testing.T) {
	const limit = 1024
	h := managementHarness(t, testutil.WithServiceOptions(func(o *service.Options) { o.MaxUpload = limit }))
	cookie := h.session(h.ts.AdminKey)
	for _, accept := range []string{"application/json", "text/html"} {
		body, writer := uploadBody(t, cookie)
		if accept == "application/json" {
			uploadPart(t, writer, "first", "ok")
		}
		uploadPart(t, writer, "big", strings.Repeat("x", 2<<20))
		uploadPart(t, writer, "later", "no")
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		total := body.Len()
		req := httptest.NewRequest("POST", "/_vela/upload", body)
		req.Header.Set("Cookie", cookie)
		req.Header.Set("Accept", accept)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Content-Type", writer.FormDataContentType())
		rec := httptest.NewRecorder()
		h.ts.Server.Handler().ServeHTTP(rec, req)
		if rec.Code != 413 || rec.Header().Get("Connection") != "close" || total-body.Len() > limit+(1<<20) {
			t.Fatalf("status %d, headers %v, bytes read %d", rec.Code, rec.Header(), total-body.Len())
		}
		if accept == "application/json" {
			var response struct {
				Error   struct{ Code, Message string }
				Results []struct {
					Name, Path, Code, Error string
					Success                 bool
				}
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if response.Error.Code != "too_large" || response.Error.Message == "" || len(response.Results) != 2 {
				t.Fatal(rec.Body.String())
			}
			first, second := response.Results[0], response.Results[1]
			if !first.Success || first.Path != "docs/first" || first.Name != "first" ||
				second.Success || second.Name != "big" || second.Path != "docs/big" ||
				second.Code != response.Error.Code || second.Error != response.Error.Message {
				t.Fatal(rec.Body.String())
			}
			expectStatus(t, h.as(cookie, "GET", "/docs/first"), 200)
		}
	}
	expectStatus(t, h.as(cookie, "GET", "/docs/later"), 404)
}

func TestUploadPartCounts(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	for _, kind := range []string{"late", "fields", "files", "interrupted"} {
		t.Run(kind, func(t *testing.T) {
			body, writer := uploadBody(t, cookie)
			switch kind {
			case "late":
				uploadPart(t, writer, "late", "a")
				if err := writer.WriteField("extra", "x"); err != nil {
					t.Fatal(err)
				}
			case "fields":
				for i := 0; i < 6; i++ {
					if err := writer.WriteField(fmt.Sprint(i), "x"); err != nil {
						t.Fatal(err)
					}
				}
				uploadPart(t, writer, "field", "x")
			case "files":
				for i := 0; i < 1001; i++ {
					uploadPart(t, writer, "late", "x")
				}
			case "interrupted":
				uploadPart(t, writer, "first", "a")
				uploadPart(t, writer, "second", "b")
			}
			if kind != "interrupted" {
				if err := writer.Close(); err != nil {
					t.Fatal(err)
				}
			}
			r := h.do("POST", "/_vela/upload", "", body, "Cookie", cookie, "Content-Type", writer.FormDataContentType(), "Sec-Fetch-Site", "same-origin", "Accept", "application/json")
			if kind == "interrupted" {
				expectStatus(t, r, 200)
				if !bytes.Contains(r.body, []byte(`"code":"interrupted"`)) {
					t.Fatal(string(r.body))
				}
				expectStatus(t, h.as(cookie, "GET", "/docs/first"), 200)
				expectStatus(t, h.as(cookie, "GET", "/docs/second"), 404)
				files, err := os.ReadDir(filepath.Join(h.ts.DataDir, "tmp"))
				if err != nil || len(files) != 0 {
					t.Fatalf("temporary files %v: %v", files, err)
				}
			} else {
				expectStatus(t, r, 400)
			}
		})
	}
}

func TestUploadRevokedDuringSecondFile(t *testing.T) {
	h := managementHarness(t)
	key, err := h.ts.Service.CreateKey(t.Context(), "writer", api.ScopeRW, "docs/")
	if err != nil {
		t.Fatal(err)
	}
	cookie := h.session(key.Full)
	body, writer := uploadBody(t, cookie)
	uploadPart(t, writer, "first", "a")
	uploadPart(t, writer, "second", strings.Repeat("b", 16384))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	cut := bytes.Index(body.Bytes(), bytes.Repeat([]byte("b"), 8192)) + 8192
	stream := io.MultiReader(io.LimitReader(body, int64(cut)), revokeReader{func() {
		if err := h.ts.Service.RevokeKey(t.Context(), key.Key.ID); err != nil {
			t.Error(err)
		}
	}}, body)
	req := httptest.NewRequest("POST", "/_vela/upload", stream)
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ts.Server.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"code":"forbidden"`) {
		t.Fatal(rec.Body.String())
	}
	admin := h.session(h.ts.AdminKey)
	expectStatus(t, h.as(admin, "GET", "/docs/first"), 200)
	expectStatus(t, h.as(admin, "GET", "/docs/second"), 404)
	files, err := filepath.Glob(filepath.Join(h.ts.DataDir, "blobs", "*", "*", "*"))
	if err != nil || len(files) != 1 {
		t.Fatalf("blobs: %v %v", files, err)
	}
}

type revokeReader struct{ revoke func() }

func (r revokeReader) Read([]byte) (int, error) { r.revoke(); return 0, io.EOF }

func TestUploadStorageFailure(t *testing.T) {
	h := managementHarness(t)
	cookie := h.session(h.ts.AdminKey)
	if err := os.Rename(filepath.Join(h.ts.DataDir, "tmp"), filepath.Join(h.ts.DataDir, "unavailable")); err != nil {
		t.Fatal(err)
	}
	r := h.manageUpload(cookie, "application/json", "docs/", "file")
	expectStatus(t, r, 200)
	if !bytes.Contains(r.body, []byte(`"code":"failed"`)) || !bytes.Contains(r.body, []byte("The upload failed. Try again.")) {
		t.Fatal(string(r.body))
	}
}
