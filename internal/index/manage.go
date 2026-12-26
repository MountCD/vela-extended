package index

import (
	"io"
	"time"
)

// ManagePage carries a server-validated form or the trash listing.
type ManagePage struct {
	Page
	Action, Target, Error string
	// ID identifies the trash operation to restore.
	ID       string
	Selected []string
	Fields   []Field
	Groups   []Group
	// TrashBefore and TrashNext are the current and next page cursors.
	TrashBefore, TrashNext int64
	Uploads                []UploadResult
}

// UploadResult describes a single file in a multipart upload.
type UploadResult struct {
	Name, Error string
}

// Field describes a native input. Options select a drop-down list.
type Field struct {
	Name, Label, Type, Value string
	Options                  []string
	Required                 bool
}

// Group represents a recoverable trash operation.
type Group struct {
	ID, Name  string
	Count     int
	DeletedAt time.Time
}

// RenderManage renders the authenticated management page.
func (t *Theme) RenderManage(w io.Writer, p ManagePage) error {
	return render(w, t.manageTmpl, p)
}
