package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/index"
	"go.xchunk.org/vela/internal/mimetype"
	"go.xchunk.org/vela/internal/service"
)

func entryAction(name string) func(*Server, *manageRequest) {
	return func(s *Server, m *manageRequest) { s.manageEntry(m, name) }
}

func (s *Server) manageEntry(m *manageRequest, action string) {
	w, r, p, view, values := m.w, m.r, &m.p, m.view, m.form
	target := values.Get("path")
	selected := values["selected"]
	bulk := action == "bulk"
	if (action == "move" || action == "visibility") && r.Method == http.MethodPost {
		target = ""
		if len(selected) == 0 {
			s.publicError(w, r, http.StatusBadRequest, "Nothing selected", "Select files or directories first.")
			return
		}
	}
	if bulk {
		target = ""
		action = values.Get("action")
		if len(selected) == 0 || (action != "move" && action != "metadata" && action != "visibility" && action != "trash") {
			s.publicError(w, r, http.StatusBadRequest, "Nothing selected", "Select files or directories first.")
			return
		}
		if action == "metadata" && len(selected) == 1 && !strings.HasSuffix(selected[0], "/") {
			target = selected[0]
		}
		if action == "trash" {
			action = "trash/delete"
		}
	}
	if r.Method != http.MethodPost && (action == "rename" || action == "move" || action == "visibility" || action == "metadata") {
		if _, err := s.svc.CountSelection(r.Context(), *p, []string{target}); err != nil {
			s.manageLookupFailure(m, err)
			return
		}
	}
	if action == "directory/edit" && values.Has("path") {
		selected = []string{target}
	}
	if target != "" && action != "directory" {
		selected = []string{target}
	}
	if action == "rename" || action == "move" {
		// Keep invalid selections for service validation on submission.
		for i, raw := range selected {
			if path, _, err := api.CleanPath(raw); err == nil {
				selected[i] = path
			}
		}
		if target != "" {
			target = selected[0]
		}
	}
	directory := values.Get("directory")
	if target != "" {
		directory = api.ParentPrefix(target)
	}
	if action == "directory" && r.Method != http.MethodPost {
		directory = target
	}
	if action == "trash" || action == "trash/restore" {
		directory = p.Prefix
	}
	if len(selected) > 0 && target == "" {
		directory = api.ParentPrefix(selected[0])
	}
	// The parent of a scoped key's own directory is outside its authority.
	if (action == "directory/edit" || action == "visibility") && len(selected) == 1 && selected[0] == p.Prefix {
		directory = p.Prefix
	}
	directory, err := api.CleanPrefix(directory)
	if err != nil {
		s.manageMissing(w, r)
		return
	}
	if err := s.svc.CheckDirectoryWrite(*p, directory); err != nil {
		s.manageLookupFailure(m, err)
		return
	}
	if action == "directory" && r.Method != http.MethodPost {
		s.renderFolder(m, directory)
		return
	}
	page := index.ManagePage{Page: index.BuildPage(s.site(), s.opts.Version, directory, nil, nil, s.opts.Clock.Now(), view, managementActions(view, p)), Action: action, Target: target}
	page.Title = manageActions[action].title
	page.Path = folderURL(directory)
	page.Cancel, page.Submit = page.Path, page.Title
	if action == "directory/new" {
		page.Target = ""
		page.Submit = "Create directory"
	}
	if action == "move" || action == "visibility" {
		page.Target = ""
	}
	if page.Target == "" && action != "directory/edit" {
		page.Entries = selected
	}
	status := http.StatusOK
	var invalidField string
	submit := action == "rename" || action == "trash/delete" || action == "directory/new" || action == "trash/restore" || (!bulk && values.Get("apply") == "1")
	if action == "move" {
		submit = !bulk && !values.Has("browse") && values.Get("go") == "1"
	}
	if r.Method == http.MethodPost && submit {
		var restored int
		dest, undo, err := s.applyManagement(r, *p, action, selected, directory, values, &restored)
		if err == nil {
			result := map[string]string{"directory/new": "", "rename": "renamed", "move": "moved", "metadata": "saved", "visibility": "saved", "directory/edit": "saved", "trash/delete": "trashed", "trash/restore": "restored"}[action]
			n := restored
			if action == "move" {
				n = len(selected)
			}
			s.redirectResult(m, dest, result, n, undo)
			return
		}
		var handled bool
		status, page.Error, handled = s.manageFailure(m, err)

		if handled {
			return
		}
		if status == http.StatusUnprocessableEntity {
			invalidField = formErrorField(err)
		}
	}
	if err := s.managementFields(r, *p, &page, directory, values); err != nil {
		invalidField = ""
		var handled bool
		status, page.Error, handled = s.manageFailure(m, err)
		if handled {
			return
		}
	}
	if !bulk && r.Method == http.MethodPost && status != http.StatusPreconditionFailed && (!bulk || action != "move") {
		applySubmittedFields(page.Fields, values)
	}
	if invalidField != "" {
		for i, field := range page.Fields {
			if field.Name == invalidField && field.Type != "hidden" {
				page.Fields[i].Error = page.Error
				page.Error = ""
				break
			}
		}
	}
	w.WriteHeader(status)
	s.renderManagement(w, page)
}

func (s *Server) managementFields(r *http.Request, p service.Principal, page *index.ManagePage, directory string, values url.Values) error {
	field := func(name, label, value string, options ...string) {
		f := index.Field{Name: name, Label: label, Value: value, Type: "text"}
		if len(options) > 0 {
			f.Type = "select"
		}
		for _, option := range options {
			f.Options = append(f.Options, index.Option{Value: option, Label: option})
		}
		page.Fields = append(page.Fields, f)
	}
	hidden := func(name, value string) {
		page.Fields = append(page.Fields, index.Field{Name: name, Value: value, Type: "hidden"})
	}
	if page.Action != "upload" && page.Action != "rename" && page.Action != "move" {
		hidden("apply", "1")
	}
	switch page.Action {
	case "directory/new":
		hidden("directory", directory)
		field("name", "Name", "")
	case "upload":
		hidden("directory", directory)
		field("visibility", "Visibility", page.Session.Visibility, "private", "unlisted", "public")
		page.Fields = append(page.Fields, index.Field{Name: "file", Label: "Files", Type: "file", Required: true})
	case "rename":
		if !strings.HasSuffix(page.Target, "/") {
			obj, err := s.svc.Stat(r.Context(), p, page.Target)
			if err != nil {
				return err
			}
			hidden("id", obj.ID)
			hidden("revision", strconv.FormatInt(obj.Revision, 10))
		}
		field("name", "Name", api.BaseName(page.Target))
	case "move":
		return s.movePicker(r, p, page, directory, values)
	case "visibility":
		count, common, version, err := s.svc.SelectionVisibility(r.Context(), p, page.Entries)
		if err != nil {
			return err
		}
		if len(page.Entries) == 1 && !strings.HasSuffix(page.Entries[0], "/") {
			obj, err := s.svc.Stat(r.Context(), p, page.Entries[0])
			if err != nil {
				return err
			}
			common = obj.Visibility
			hidden("id", obj.ID)
			hidden("revision", strconv.FormatInt(obj.Revision, 10))
		}
		hidden("selection_version", version)
		for _, entry := range page.Entries {
			if strings.HasSuffix(entry, "/") {
				page.Info = append(page.Info, fmt.Sprintf("Changes %d files. Files added later are not affected.", count))
				break
			}
		}
		page.Fields = append(page.Fields, index.Field{Name: "visibility", Label: "Visibility", Type: "radio", Value: string(common), Required: true, Options: []index.Option{
			{Value: "public", Label: "Public: listed and open to everyone"},
			{Value: "unlisted", Label: "Unlisted: open to anyone with the URL"},
			{Value: "private", Label: "Private: only with a key or a signed link", Hint: "Existing signed links keep working until they expire."},
		}})
	case "metadata":
		var obj api.Object
		if page.Target != "" {
			var err error
			obj, err = s.svc.Stat(r.Context(), p, page.Target)
			if err != nil {
				return err
			}
			hidden("id", obj.ID)
			hidden("revision", strconv.FormatInt(obj.Revision, 10))
			field("title", "Title", obj.Title)
			field("description", "Description", obj.Description)
			page.Fields[len(page.Fields)-1].Type = "textarea"
			if obj.Target == nil {
				field("content_type", "Content type", obj.ContentType)
			}
		} else {
			page.Title = fmt.Sprintf("Edit metadata of %d entries", len(page.Entries))
			field("tag_action", "Tags", "keep", "keep", "add", "remove", "replace")
		}
		field("tags", "Tags", strings.Join(obj.Tags, ", "))
		field("disposition", "Disposition", string(obj.Disposition), "", "inline", "attachment")
		if page.Target == "" {
			page.Fields[len(page.Fields)-1].Options[0].Label = "Keep"
			field("expires_action", "Expiry", "keep", "keep", "set", "clear")
		}
		expiry := ""
		if obj.ExpiresAt != nil {
			expiry = obj.ExpiresAt.UTC().Format(expiryLayout)
		}
		field("expires_at", "Expires (UTC)", expiry)
		page.Fields[len(page.Fields)-1].Type = "datetime-local"
	case "directory/edit":
		rule, err := s.svc.ShowDir(r.Context(), p, page.Target)
		if err != nil {
			return err
		}
		if rule.Rule == nil {
			rule.Rule = &api.DirPolicy{Index: "inherit", NoIndex: "inherit"}
		}
		field("title", "Title", rule.Rule.Title)
		field("description", "Description", rule.Rule.Description)
		page.Fields[len(page.Fields)-1].Type = "textarea"
		field("index", "Public index", string(rule.Rule.Index), "inherit", "on", "off")
		field("noindex", "Hide from search engines", string(rule.Rule.NoIndex), "inherit", "on", "off")
		if page.Target == "" {
			hidden("path", "")
		} else {
			value := ""
			if rule.Rule.Hidden {
				value = "true"
			}
			page.Fields = append(page.Fields, index.Field{Name: "hidden", Label: "Hide from the parent listing", Type: "checkbox", Value: value})
		}
		hidden("revision", strconv.FormatInt(rule.Rule.Revision, 10))
	case "trash":
		return s.trashFields(r, p, page)
	case "trash/restore":
		group, err := s.svc.TrashGroupInfo(r.Context(), p, values.Get("id"))
		if err != nil {
			return err
		}
		page.Info = append(page.Info, fmt.Sprintf("%s (%d)", trashGroupView(p, group).Name, group.Count))
		hidden("id", values.Get("id"))
		field("directory", "Restore to", "")
		page.Fields[len(page.Fields)-1].Hint = "Leave empty to use the original location."
	}
	return nil
}

func (s *Server) movePicker(r *http.Request, p service.Principal, page *index.ManagePage, directory string, values url.Values) error {
	at := directory
	if r.Method == http.MethodPost {
		if values.Has("at") {
			at = values.Get("at")
		}
		if values.Has("browse") {
			at = values.Get("browse")
		}
	}
	at, err := api.CleanPrefix(at)
	if err != nil {
		return requestError(service.ErrNotFound, "not found")
	}
	if err := s.svc.CheckDirectoryWrite(p, at); err != nil {
		return err
	}
	picker := &index.Picker{At: at}
	for prefix := at; ; prefix = api.ParentPrefix(prefix) {
		name := api.BaseName(prefix)
		if prefix == "" {
			name = "/"
		}
		picker.Crumbs = append(picker.Crumbs, index.PickerDir{Prefix: prefix, Name: name})
		if prefix == p.Prefix {
			break
		}
	}
	slices.Reverse(picker.Crumbs)
	listing, err := s.svc.IndexFor(r.Context(), at, &p)
	if err != nil && !errors.Is(err, service.ErrNotFound) {
		return err
	}
	selected := make(map[string]bool, len(page.Entries))
	for _, path := range page.Entries {
		selected[path] = true
	}
	for _, dir := range listing.Dirs {
		if !selected[dir.Path] && s.svc.CheckDirectoryWrite(p, dir.Path) == nil {
			picker.Dirs = append(picker.Dirs, index.PickerDir{Prefix: dir.Path, Name: api.BaseName(dir.Path)})
		}
	}
	page.Picker = picker
	page.Submit = "Move here"
	page.Fields = append(page.Fields, index.Field{Name: "directory", Label: "Or enter a directory", Type: "text", Hint: "It is created if it does not exist."})
	return nil
}

func (s *Server) applyManagement(r *http.Request, p service.Principal, action string, selected []string, directory string, values url.Values, restored *int) (string, string, error) {
	ctx := r.Context()
	name := values.Get("name")
	rawDest := values.Get("directory")
	if action == "move" && rawDest == "" {
		rawDest = values.Get("at")
	}
	dest, err := api.CleanPrefix(rawDest)
	if err != nil {
		if action == "move" || action == "trash/restore" {
			return "", "", fieldError("directory", "invalid directory")
		}
		return "", "", requestError(service.ErrInvalidPath, "invalid directory")
	}
	invalid := requestError(service.ErrInvalidRequest, "invalid request")
	switch action {
	case "directory/new", "rename":
		const nameError = "Use a name without slashes, control characters or a leading reserved word."
		if name == "" || strings.Contains(name, "/") {
			return "", "", fieldError("name", nameError)
		}
		next, err := api.CleanPrefix(directory + name + "/")
		if err != nil {
			return "", "", fieldError("name", nameError)
		}
		if action == "directory/new" {
			return next, "", s.checkNewDirectory(r, p, next)
		}
		if values.Get("path") == "" || len(selected) != 1 {
			return "", "", invalid
		}
		source := selected[0]
		recursive := strings.HasSuffix(source, "/")
		target := next
		opts := service.MoveOptions{Rename: true}
		if !recursive {
			target = strings.TrimSuffix(next, "/")
			revision, err := strconv.ParseInt(values.Get("revision"), 10, 64)
			if err != nil || revision <= 0 || values.Get("id") == "" {
				return "", "", invalid
			}
			opts.Expect = service.Precondition{ID: values.Get("id"), Revision: revision}
		}
		if source == target {
			if !recursive {
				return directory, "", s.svc.CheckObjectPrecondition(ctx, p, source, opts.Expect)
			}
			_, err := s.svc.CountSelection(ctx, p, selected)
			return directory, "", err
		}
		if err := s.checkNewDirectory(r, p, next); err != nil {
			return "", "", err
		}
		_, err = s.svc.MoveBatch(ctx, p, []api.MoveRequest{{From: source, To: target, Recursive: recursive}}, opts)
		return directory, "", err
	case "trash/restore":
		group, err := s.svc.TrashGroupInfo(ctx, p, values.Get("id"))
		if err != nil {
			return "", "", err
		}
		*restored, err = s.svc.RestoreGroup(ctx, p, values.Get("id"), dest)
		if rawDest == "" {
			dest = group.Base
		}
		if !p.Covers(dest) {
			dest = p.Prefix
		}
		return dest, "", err
	case "trash/delete":
		group, err := s.svc.TrashBatch(ctx, p, selected)
		return directory, group.ID, err
	}
	if len(selected) == 0 {
		return "", "", invalid
	}
	revision, _ := strconv.ParseInt(values.Get("revision"), 10, 64)
	switch action {
	case "move":
		if err := s.svc.CheckDirectoryWrite(p, dest); err != nil {
			return "", "", err
		}
		if _, err := s.svc.CountSelection(ctx, p, selected); err != nil {
			return "", "", err
		}
		if dest == directory {
			return "", "", fieldError("directory", "Choose another directory.")
		}
		moves := make([]api.MoveRequest, 0, len(selected))
		for _, source := range selected {
			target := dest + api.BaseName(source)
			recursive := strings.HasSuffix(source, "/")
			if recursive {
				target += "/"
			}
			moves = append(moves, api.MoveRequest{From: source, To: target, Recursive: recursive})
		}
		_, err = s.svc.MoveBatch(ctx, p, moves, service.MoveOptions{})
		directory = dest
	case "directory/edit":
		if revision < 0 || strconv.FormatInt(revision, 10) != values.Get("revision") {
			return "", "", invalid
		}
		if err := validateFormText(values); err != nil {
			return "", "", err
		}
		patch := api.DirPolicyPatch{Title: api.Some(values.Get("title")), Index: api.Some(api.IndexMode(values.Get("index"))), NoIndex: api.Some(api.IndexMode(values.Get("noindex"))), Hidden: api.Some(values.Has("hidden"))}
		current, lookupErr := s.svc.ShowDir(ctx, p, selected[0])
		if lookupErr != nil {
			return "", "", lookupErr
		}
		if current.Rule == nil || values.Get("description") != lineBreaks.Replace(current.Rule.Description) {
			patch.Description = api.Some(values.Get("description"))
		}
		_, err = s.svc.PatchDir(ctx, p, selected[0], patch, service.DirWriteOptions{IfMatch: revision, IfNoneMatch: revision == 0})
	case "visibility", "metadata":
		var batch service.BatchPatch
		patch := &batch.Patch
		single := values.Get("path") != "" && !strings.HasSuffix(selected[0], "/")
		if action == "visibility" {
			visibility := api.Visibility(values.Get("visibility"))
			if !visibility.Valid() {
				return "", "", fieldError("visibility", "choose a visibility")
			}
			patch.Visibility = api.Some(visibility)
			if len(selected) == 1 && !strings.HasSuffix(selected[0], "/") {
				if revision <= 0 || values.Get("id") == "" {
					return "", "", invalid
				}
				_, err = s.svc.PatchObject(ctx, p, selected[0], *patch, service.Precondition{ID: values.Get("id"), Revision: revision})
				return directory, "", err
			}
			batch.SelectionVersion = values.Get("selection_version")
			if batch.SelectionVersion == "" {
				return "", "", invalid
			}
		} else {
			tags := strings.FieldsFunc(values.Get("tags"), func(c rune) bool { return c == ',' })
			for i := range tags {
				tags[i] = strings.TrimSpace(tags[i])
			}
			if single {
				return directory, "", s.editMetadata(r, p, selected[0], values, tags, revision)
			}
			switch values.Get("tag_action") {
			case "add":
				batch.AddTags = tags
			case "remove":
				batch.RemoveTags = tags
			case "replace":
				patch.Tags = api.Some(tags)
			case "", "keep":
			default:
				return "", "", fieldError("tag_action", "invalid tag action")
			}
			if v := values.Get("disposition"); v != "" {
				patch.Disposition = api.Some(api.Disposition(v))
			}
			switch values.Get("expires_action") {
			case "set":
				expiry, err := time.Parse(expiryLayout, values.Get("expires_at"))
				if err != nil {
					return "", "", fieldError("expires_at", "invalid expiry")
				}
				patch.ExpiresAt = api.Some(expiry)
			case "clear":
				patch.ExpiresAt = api.Null[time.Time]()
			case "", "keep":
			default:
				return "", "", fieldError("expires_action", "invalid expiry action")
			}
			if patch.IsEmpty() && len(batch.AddTags)+len(batch.RemoveTags) == 0 {
				return "", "", requestError(service.ErrInvalidRequest, "Choose at least one change.")
			}
			if err := s.validateMetadataFields(batch); err != nil {
				return "", "", err
			}
		}
		_, err = s.svc.PatchBatch(ctx, p, selected, batch)
	default:
		return "", "", invalid
	}
	return directory, "", err
}

// Browsers submit textarea line breaks as CRLF, even for stored LF text.
var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// Validate the text before submitting the patch so the form can identify
// the input that failed the same checks used by the service.
func validateFormText(values url.Values) error {
	if values.Has("description") {
		values.Set("description", lineBreaks.Replace(values.Get("description")))
	}
	if err := api.ValidateTitle(values.Get("title")); err != nil {
		return fieldError("title", err.Error())
	}
	if err := api.ValidateDescription(values.Get("description")); err != nil {
		return fieldError("description", err.Error())
	}
	return nil
}

// Check only submitted changes, including the tag operation chosen for a
// batch. The service still validates the final update in its own context.
func (s *Server) validateMetadataFields(batch service.BatchPatch) error {
	patch := batch.Patch
	if patch.Disposition.HasValue() && !patch.Disposition.Value.Valid() {
		return fieldError("disposition", "invalid disposition")
	}
	for _, tags := range [][]string{patch.Tags.Value, batch.AddTags, batch.RemoveTags} {
		if _, err := api.NormalizeTags(tags); err != nil {
			return fieldError("tags", err.Error())
		}
	}
	if patch.ContentType.HasValue() {
		if _, err := mimetype.Normalize(patch.ContentType.Value); err != nil {
			return fieldError("content_type", err.Error())
		}
	}
	if patch.ExpiresAt.HasValue() && !patch.ExpiresAt.Value.Truncate(time.Second).After(s.opts.Clock.Now()) {
		return fieldError("expires_at", "expires_at must be in the future")
	}
	return nil
}

// The revision belongs to the submitted draft. Pairing it with a newly
// loaded revision would let a retry overwrite a concurrent edit.
func applySubmittedFields(fields []index.Field, values url.Values) {
	for i, field := range fields {
		if field.Type == "file" || (field.Type == "hidden" && field.Name != "revision" && field.Name != "id") {
			continue
		}
		if field.Type == "checkbox" {
			fields[i].Value = ""
			if values.Has(field.Name) {
				fields[i].Value = "true"
			}
			continue
		}
		if values.Has(field.Name) || field.Name == "revision" {
			fields[i].Value = values.Get(field.Name)
		}
	}
}

const expiryLayout = "2006-01-02T15:04"

func (s *Server) editMetadata(r *http.Request, p service.Principal, path string, values url.Values, tags []string, revision int64) error {
	if err := validateFormText(values); err != nil {
		return err
	}
	ctx := r.Context()
	obj, err := s.svc.Stat(ctx, p, path)
	if err != nil {
		return err
	}
	var patch api.ObjectPatch
	if values.Has("title") && values.Get("title") != obj.Title {
		patch.Title = api.Some(values.Get("title"))
	}
	if values.Has("description") && values.Get("description") != lineBreaks.Replace(obj.Description) {
		patch.Description = api.Some(values.Get("description"))
	}
	if values.Has("tags") {
		normalized, err := api.NormalizeTags(tags)
		if err != nil {
			return fieldError("tags", err.Error())
		}
		if !slices.Equal(normalized, obj.Tags) {
			patch.Tags = api.Some(normalized)
		}
	}
	if values.Has("content_type") {
		value := values.Get("content_type")
		if obj.Target != nil {
			return fieldError("content_type", "the content type of a symlink follows its target")
		}
		if value == "" {
			patch.ContentType = api.Null[string]()
		} else if value != obj.ContentType {
			patch.ContentType = api.Some(value)
		}
	}
	if v := values.Get("disposition"); v != "" && v != string(obj.Disposition) {
		patch.Disposition = api.Some(api.Disposition(v))
	}
	current := ""
	if obj.ExpiresAt != nil {
		current = obj.ExpiresAt.UTC().Format(expiryLayout)
	}
	if v := values.Get("expires_at"); values.Has("expires_at") && v != current {
		if v == "" {
			patch.ExpiresAt = api.Null[time.Time]()
		} else {
			expiry, err := time.Parse(expiryLayout, v)
			if err != nil {
				expiry, err = time.Parse(time.RFC3339, v)
			}
			if err != nil {
				return fieldError("expires_at", "invalid expiry")
			}
			patch.ExpiresAt = api.Some(expiry)
		}
	}
	if err := s.validateMetadataFields(service.BatchPatch{Patch: patch}); err != nil {
		return err
	}
	id := values.Get("id")
	if revision != obj.Revision || id != "" && id != obj.ID {
		return &service.Error{Kind: service.ErrPreconditionFailed}
	}
	if id == "" {
		return fieldError("id", "missing entry ID")
	}
	if !patch.Title.Set && !patch.Description.Set && !patch.Tags.Set && !patch.Disposition.Set && !patch.ContentType.Set && !patch.ExpiresAt.Set {
		return nil
	}
	_, err = s.svc.PatchObject(ctx, p, path, patch, service.Precondition{ID: id, Revision: revision})
	return err
}
