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
	page := BuildPage(Site{Title: "Vela"}, "test", "docs/", []DirEntry{{Path: "docs/a/"}, {Path: "other/"}}, []domain.Object{{Path: "docs/b.txt"}}, now, session, func(path string) Actions {
		if !strings.HasPrefix(path, "docs/") {
			return Actions{}
		}
		return Actions{Upload: true, Select: true, Rename: true, Move: true, Trash: true, EditVisibility: true, EditDirectory: strings.HasSuffix(path, "/"), EditMetadata: !strings.HasSuffix(path, "/"), Download: !strings.HasSuffix(path, "/")}
	})
	var buf bytes.Buffer
	if err := theme.RenderIndex(&buf, page); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"directory/edit?path=docs%2fa%2f", "metadata?path=docs%2fb.txt", "name=\"csrf\""} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(buf.String(), "Actions for other/") || strings.Count(buf.String(), `class="menu"`) != 2 {
		t.Error("unexpected menu")
	}
	if strings.Contains(buf.String(), "<script") {
		t.Error("unexpected script")
	}
	menu := strings.Split(buf.String(), "Actions for b.txt")[1]
	for _, label := range []string{"Download", "Rename", "Move", "Edit metadata", "Change visibility", "Move to trash"} {
		_, rest, ok := strings.Cut(menu, label)
		if !ok {
			t.Fatalf("missing or misplaced %s", label)
		}
		menu = rest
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
