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
	if strings.Count(buf.String(), `<script type="module" src="/_vela/assets/`) != 2 || strings.Contains(buf.String(), "selection.js") {
		t.Error("expected just the upload and drag modules")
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
	if err := theme.RenderManage(&buf, ManagePage{Page: page, Action: "visibility", Fields: []Field{{Name: "visibility", Type: "select", Options: []Option{{Value: "private", Label: "private"}, {Value: "public", Label: "public"}}, Value: "private"}}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "selected>private") {
		t.Error("missing selected visibility")
	}
}

func TestFormFields(t *testing.T) {
	theme, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	page := ManagePage{Page: Page{Session: &Session{}}, Action: "metadata", Submit: "Save", Cancel: "/", Entries: make([]string, 12)}
	for _, kind := range []string{"text", "textarea", "select", "radio", "checkbox", "file", "datetime-local", "hidden"} {
		field := Field{Type: kind, Name: kind, Label: kind, Value: "chosen", Hint: "Hint"}
		if kind == "text" || kind == "textarea" {
			field.Value = `"<script>`
			field.Error = "Invalid"
		}
		if kind == "select" || kind == "radio" {
			field.Options = []Option{{Value: "chosen", Label: "Choice"}}
		}
		page.Fields = append(page.Fields, field)
	}
	var buf bytes.Buffer
	if err := theme.RenderManage(&buf, page); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	for _, want := range []string{`<legend>radio</legend>`, `selected>Choice`, `and 2 more`, `aria-describedby="text-message"`, `aria-describedby="select-message"`, `&lt;script&gt;`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(html, "<script>") || strings.Count(html, "autofocus") != 1 || strings.Count(html, "checked") != 2 || strings.Count(html, `name="selected"`) != 12 {
		t.Error("invalid form markup")
	}
}
