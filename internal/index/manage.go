package index

import (
	"io"
	"time"
)

// ManagePage carries a server-validated form or the trash listing.
type ManagePage struct {
	Page
	Action, Submit, Cancel, Error string
	Info, Entries                 []string
	Target                        string
	Fields                        []Field
	Picker                        *Picker
	Trash                         *TrashView
	Results                       []UploadRow
}

// Picker describes the available destination directories.
type Picker struct {
	At           string
	Crumbs, Dirs []PickerDir
}

// PickerDir identifies a destination or breadcrumb.
type PickerDir struct{ Prefix, Name string }

// TrashView carries one page of recoverable groups.
type TrashView struct {
	Groups       []Group
	Before, Next int64
}

// UploadRow describes a single file in a multipart upload.
type UploadRow struct{ Name, Error string }

// Option describes a choice in a select or radio group.
type Option struct{ Value, Label, Hint string }

// Field describes a native input and its validation state.
type Field struct {
	Name, Label, Type, Value string
	Options                  []Option
	Hint, Error              string
	Required, Autofocus      bool
	MaxLength                int
}

// MoreEntries counts the paths omitted from the visible summary.
func (p ManagePage) MoreEntries() int { return max(0, len(p.Entries)-10) }

// Group represents a recoverable trash operation.
type Group struct {
	ID, Name, Location string
	Count              int
	DeletedAt          time.Time
}

// RenderManage renders the authenticated management page.
func (t *Theme) RenderManage(w io.Writer, p ManagePage) error {
	for i, field := range p.Fields {
		if field.Error != "" {
			p.Fields = append([]Field(nil), p.Fields...)
			for j := range p.Fields {
				p.Fields[j].Autofocus = j == i
			}
			break
		}
	}
	return render(w, t.manageTmpl, p)
}
