package index

import (
	"bytes"
	"strings"
	"testing"

	"go.xchunk.org/vela/internal/domain"
)

func TestManagementControls(t *testing.T) {
	t.Parallel()
	theme, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	session := &Session{Prefix: "docs/", Write: true, CSRF: "token"}
	page := BuildPage(Site{Title: "Vela"}, "test", "docs/", []DirEntry{{Path: "docs/a/"}}, []domain.Object{{Path: "docs/b.txt"}}, now, session)
	var buf bytes.Buffer
	if err := theme.RenderIndex(&buf, page); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"drag-drop.js", "directory/edit?path=docs%2fa%2f", "metadata?path=docs%2fb.txt", "name=\"csrf\""} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
	buf.Reset()
	session.Select, session.All = true, true
	if err := theme.RenderIndex(&buf, page); err != nil {
		t.Fatal(err)
	}
	if strings.Count(buf.String(), "checked") != 2 {
		t.Error("select all should check both entries")
	}
	buf.Reset()
	if err := theme.RenderManage(&buf, ManagePage{Page: page, Action: "visibility", Fields: []Field{{Name: "visibility", Options: []string{"private", "public"}, Value: "private"}}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "selected>private") {
		t.Error("missing selected visibility")
	}
}
