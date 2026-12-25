package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/index"
	"go.xchunk.org/vela/internal/service"
)

var managementRoutes = map[string]string{
	"directory": "Create directory", "upload": "Upload", "rename": "Rename", "move": "Move",
	"metadata": "Edit metadata", "visibility": "Change visibility", "directory/edit": "Edit directory",
	"bulk": "Select", "trash": "Trash", "trash/delete": "Move to trash", "trash/restore": "Restore",
}

func (s *Server) managementSession(r *http.Request, p *service.Principal) *index.Session {
	view := sessionPage(r, p)
	if view != nil && s.opts.WebWrite && p.Scope.Allows(api.ScopeRW) {
		view.Write = true
		view.CSRF = s.csrfToken(r)
		view.Visibility = string(s.svc.DefaultVisibility())
		view.Select = r.URL.Query().Get("select") == "1"
		view.All = view.Select && r.URL.Query().Get("all") == "1"
		switch r.URL.Query().Get("result") {
		case "saved":
			view.Notice = "Changes saved."
		case "trashed":
			view.Notice = "Moved to trash."
			view.Undo = r.URL.Query().Get("undo")
		}
	}
	return view
}

func (s *Server) manage(w http.ResponseWriter, r *http.Request, action string) {
	p := s.session(r)
	if p != nil && p.UserID != "" {
		subject := r.URL.Query().Get("path")
		if subject == "" {
			subject = r.URL.Query().Get("directory")
		}
		if r.Method == http.MethodPost && action != "upload" {
			r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
			if !s.sameOrigin(r) || r.ParseForm() != nil {
				http.Error(w, "Invalid form", http.StatusForbidden)
				return
			}
			subject = r.PostForm.Get("path")
			if subject == "" {
				subject = r.PostForm.Get("directory")
			}
			if selected := r.PostForm["selected"]; len(selected) > 0 {
				subject = selected[0]
			}
		}
		if subject != "" {
			scoped := p.ForPath(subject)
			p = &scoped
		}
	}
	view := s.managementSession(r, p)
	s.htmlHeaders(w.Header(), true)
	if view == nil || !view.Write {
		s.publicError(w, r, http.StatusNotFound, "Not found", "")
		return
	}
	if r.Method == http.MethodPost && action == "trash" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Method == http.MethodPost && action == "upload" {
		s.webUpload(w, r, *p, view)
		return
	}
	values := r.URL.Query()
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
		if !s.sameOrigin(r) || r.ParseForm() != nil || !s.validWebPost(r, r.PostForm.Get("csrf")) {
			http.Error(w, "Invalid form", http.StatusForbidden)
			return
		}
		values = r.PostForm
	} else if r.Method != http.MethodGet || action == "bulk" || action == "trash/delete" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	target := values.Get("path")
	selected := values["selected"]
	if action == "bulk" {
		action = values.Get("action")
		if action == "all" {
			http.Redirect(w, r, folderURL(values.Get("directory"))+"&select=1&all=1", http.StatusSeeOther) // #nosec G710 -- local path with escaped query and validated segments.
			return
		}
		if len(selected) == 0 || (action != "move" && action != "metadata" && action != "visibility" && action != "trash") {
			http.Error(w, "Select files or directories first.", http.StatusBadRequest)
			return
		}
		if action == "trash" {
			action = "trash/delete"
		}
	}
	if target != "" && action != "directory" {
		selected = []string{target}
	}
	directory := values.Get("directory")
	if target != "" {
		directory = api.ParentPrefix(target)
	}
	if action == "directory" && r.Method == http.MethodGet {
		directory = target
	}
	if action == "trash" || action == "trash/restore" {
		directory = p.Prefix
	}
	if len(selected) > 0 && target == "" {
		directory = api.ParentPrefix(selected[0])
	}
	directory, err := api.CleanPrefix(directory)
	if err != nil || !api.IsWithin(directory, p.Prefix) {
		s.publicError(w, r, 404, "Not found", "")
		return
	}
	if action == "directory" && r.Method == http.MethodGet && values.Get("new") != "1" {
		s.renderFolder(w, r, directory, view)
		return
	}
	page := index.ManagePage{Page: index.BuildPage(s.site(), s.opts.Version, directory, nil, nil, s.opts.Clock.Now(), view), Action: action, Target: target, ID: values.Get("id")}
	page.Title = managementRoutes[action]
	page.Path = folderURL(directory)
	if action == "directory" {
		page.Target = ""
	}
	if target == "" {
		page.Selected = selected
	}
	if r.Method == http.MethodPost && (action == "trash/delete" || action == "directory" || action == "trash/restore" || values.Get("apply") == "1" || (action == "move" && r.Header.Get("X-Vela-CSRF") != "")) {
		dest, undo, err := s.applyManagement(r, *p, action, selected, directory, values)
		if err == nil {
			result := "saved"
			if undo != "" {
				result = "trashed"
			}
			http.Redirect(w, r, folderURL(dest)+"&result="+result+"&undo="+url.QueryEscape(undo), http.StatusSeeOther) // #nosec G710 -- local path with escaped query and validated segments.
			return
		}
		page.Error = "The operation failed. Check the destination, permissions and current file versions."
		if action == "trash/delete" {
			http.Error(w, page.Error, http.StatusConflict)
			return
		}
	}
	if err := s.managementFields(r, *p, &page, directory); err != nil {
		s.publicError(w, r, 404, "Not found", "")
		return
	}
	s.renderManagement(w, page)
}

func folderURL(directory string) string {
	return "/_vela/directory?path=" + url.QueryEscape(directory)
}

func (s *Server) renderFolder(w http.ResponseWriter, r *http.Request, directory string, view *index.Session) {
	listing, err := s.svc.IndexFor(r.Context(), directory, s.session(r))
	if err == nil && (len(listing.Files) > 0 || len(listing.Dirs) > 0) {
		target := "/" + api.EscapePath(directory)
		query := r.URL.Query()
		query.Del("path")
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
		http.Redirect(w, r, target, http.StatusSeeOther) // #nosec G710 -- local path with escaped query and validated segments.
		return
	}
	if err != nil && !errors.Is(err, service.ErrNotFound) {
		s.publicServiceError(w, r, err, false)
		return
	}
	page := index.BuildPage(s.site(), s.opts.Version, directory, nil, nil, s.opts.Clock.Now(), view)
	if err := s.theme.RenderIndex(w, page); err != nil {
		s.log.Error("render directory", "error", err)
	}
}

func (s *Server) renderManagement(w http.ResponseWriter, page index.ManagePage) {
	if err := s.theme.RenderManage(w, page); err != nil {
		s.log.Error("render management", "error", err)
	}
}

func (s *Server) managementFields(r *http.Request, p service.Principal, page *index.ManagePage, directory string) error {
	field := func(name, label, value string, options ...string) {
		page.Fields = append(page.Fields, index.Field{Name: name, Label: label, Value: value, Options: options, Type: "text"})
	}
	hidden := func(name, value string) {
		page.Fields = append(page.Fields, index.Field{Name: name, Value: value, Type: "hidden"})
	}
	hidden("apply", "1")
	switch page.Action {
	case "directory":
		hidden("directory", directory)
		field("name", "Directory name", "")
	case "upload":
		field("directory", "Directory", directory)
		field("visibility", "Visibility", page.Session.Visibility, "private", "unlisted", "public")
		page.Fields = append(page.Fields, index.Field{Name: "file", Label: "Files", Type: "file", Required: true})
	case "rename":
		field("name", "Name", api.BaseName(page.Target))
	case "move":
		field("directory", "Destination", directory)
	case "visibility":
		field("visibility", "Visibility", "private", "private", "unlisted", "public")
	case "metadata":
		var obj api.Object
		if page.Target != "" {
			var err error
			obj, err = s.svc.Stat(r.Context(), p, page.Target)
			if err != nil {
				return err
			}
			hidden("revision", strconv.FormatInt(obj.Revision, 10))
			field("title", "Title", obj.Title)
			field("description", "Description", obj.Description)
			if obj.Target == nil {
				field("content_type", "Content type", obj.ContentType)
			}
		} else {
			field("tag_action", "Tags", "keep", "keep", "add", "remove", "replace")
		}
		field("tags", "Tags", strings.Join(obj.Tags, ", "))
		field("disposition", "Disposition", string(obj.Disposition), "", "inline", "attachment")
		expiry := ""
		if obj.ExpiresAt != nil {
			expiry = obj.ExpiresAt.Format(time.RFC3339)
		}
		field("expires_at", "Expires (UTC)", expiry)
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
		field("index", "Index", string(rule.Rule.Index), "inherit", "on", "off")
		field("noindex", "Search engines (noindex)", string(rule.Rule.NoIndex), "inherit", "on", "off")
		field("hidden", "Hidden", strconv.FormatBool(rule.Rule.Hidden), "false", "true")
		hidden("revision", strconv.FormatInt(rule.Rule.Revision, 10))
	case "trash":
		groups, err := s.svc.ListTrashGroups(r.Context(), p)
		if err != nil {
			return err
		}
		for _, g := range groups {
			name := g.Path
			if name == "" {
				name = "Selected items"
			}
			page.Groups = append(page.Groups, index.Group{ID: g.ID, Name: name, Count: g.Count, DeletedAt: g.DeletedAt})
		}
	case "trash/restore":
		field("directory", "Destination (optional)", "")
	}
	return nil
}

func (s *Server) applyManagement(r *http.Request, p service.Principal, action string, selected []string, directory string, values url.Values) (string, string, error) {
	ctx := r.Context()
	name := values.Get("name")
	dest, err := api.CleanPrefix(values.Get("directory"))
	if err != nil {
		return "", "", err
	}
	invalid := errors.New("invalid request")
	switch action {
	case "directory", "rename":
		if name == "" || strings.Contains(name, "/") {
			return "", "", invalid
		}
		if action == "directory" {
			next, err := api.CleanPrefix(directory + name + "/")
			return next, "", err
		}
	case "trash/restore":
		_, err := s.svc.RestoreGroup(ctx, p, values.Get("id"), dest)
		return directory, "", err
	case "trash/delete":
		group, err := s.svc.TrashBatch(ctx, p, selected)
		return directory, group.ID, err
	}
	if len(selected) == 0 {
		return "", "", invalid
	}
	revision, _ := strconv.ParseInt(values.Get("revision"), 10, 64)
	switch action {
	case "move", "rename":
		moves := make([]api.MoveRequest, 0, len(selected))
		for _, source := range selected {
			target := dest + api.BaseName(source)
			if action == "rename" {
				target = directory + name
			}
			recursive := strings.HasSuffix(source, "/")
			if recursive {
				target += "/"
			}
			moves = append(moves, api.MoveRequest{From: source, To: target, Recursive: recursive})
		}
		if len(moves) == 1 {
			_, err = s.svc.MoveWithPolicies(ctx, p, moves[0])
		} else {
			_, err = s.svc.MoveBatch(ctx, p, moves)
		}
		if action == "move" {
			directory = dest
		}
	case "directory/edit":
		if !values.Has("revision") {
			return "", "", invalid
		}
		patch := api.DirPolicyPatch{Title: api.Some(values.Get("title")), Description: api.Some(values.Get("description")), Index: api.Some(api.IndexMode(values.Get("index"))), NoIndex: api.Some(api.IndexMode(values.Get("noindex"))), Hidden: api.Some(values.Get("hidden") == "true")}
		_, err = s.svc.PatchDir(ctx, p, selected[0], patch, service.DirWriteOptions{IfMatch: revision, IfNoneMatch: revision == 0})
	case "visibility", "metadata":
		var batch service.BatchPatch
		patch := &batch.Patch
		single := values.Get("path") != "" && !strings.HasSuffix(selected[0], "/")
		if action == "visibility" {
			patch.Visibility = api.Some(api.Visibility(values.Get("visibility")))
		} else {
			tags := strings.FieldsFunc(values.Get("tags"), func(c rune) bool { return c == ',' })
			for i := range tags {
				tags[i] = strings.TrimSpace(tags[i])
			}
			if single {
				if revision <= 0 {
					return "", "", invalid
				}
				patch.Title = api.Some(values.Get("title"))
				patch.Description = api.Some(values.Get("description"))
				if values.Has("content_type") {
					patch.ContentType = api.Some(values.Get("content_type"))
				}
				patch.Tags = api.Some(tags)
			} else {
				switch values.Get("tag_action") {
				case "add":
					batch.AddTags = tags
				case "remove":
					batch.RemoveTags = tags
				case "replace":
					patch.Tags = api.Some(tags)
				}
			}
			if v := values.Get("disposition"); v != "" {
				patch.Disposition = api.Some(api.Disposition(v))
			}
			if v := values.Get("expires_at"); v != "" {
				expiry, err := time.Parse(time.RFC3339, v)
				if err != nil {
					return "", "", err
				}
				patch.ExpiresAt = api.Some(expiry)
			} else if single {
				patch.ExpiresAt = api.Null[time.Time]()
			}
		}
		if single {
			_, err = s.svc.Patch(ctx, p, selected[0], *patch, revision)
		} else {
			_, err = s.svc.PatchBatch(ctx, p, selected, batch)
		}
	default:
		return "", "", invalid
	}
	return directory, "", err
}

type uploadResult struct {
	Name    string `json:"name"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

func (s *Server) webUpload(w http.ResponseWriter, r *http.Request, p service.Principal, view *index.Session) {
	if !s.sameOrigin(r) {
		http.Error(w, "Invalid origin", http.StatusForbidden)
		return
	}
	reader, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "Invalid upload", http.StatusBadRequest)
		return
	}
	fields := url.Values{}
	fields.Set("csrf", r.Header.Get("X-Vela-CSRF"))
	var results []uploadResult
	var directory string
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			http.Error(w, "Incomplete upload", http.StatusBadRequest)
			return
		}
		if part.FormName() != "file" {
			data, err := io.ReadAll(io.LimitReader(part, 8193))
			if err != nil || len(data) > 8192 || len(results) > 0 {
				http.Error(w, "Invalid form", http.StatusBadRequest)
				return
			}
			fields.Set(part.FormName(), string(data))
			continue
		}
		if !s.validWebPost(r, fields.Get("csrf")) {
			http.Error(w, "Invalid form", http.StatusForbidden)
			return
		}
		directory, err = api.CleanPrefix(fields.Get("directory"))
		p = p.ForPath(directory)
		if err != nil || !p.Scope.Allows(api.ScopeRW) || !api.IsWithin(directory, p.Prefix) {
			http.Error(w, "Invalid directory", http.StatusBadRequest)
			return
		}
		visibility, err := api.ParseVisibility(fields.Get("visibility"))
		if err != nil {
			http.Error(w, "Invalid visibility", http.StatusBadRequest)
			return
		}
		name := part.FileName()
		if name == "" || len(results) >= 1000 {
			http.Error(w, "Invalid file", http.StatusBadRequest)
			return
		}
		_, _, err = s.svc.Upload(r.Context(), p, service.UploadInput{Path: directory + name, Body: part, ContentLength: -1, Visibility: &visibility, IfNoneMatch: true})
		result := uploadResult{Name: name, Success: err == nil}
		if err != nil {
			result.Error = "Upload failed. Check the name, size and destination."
		}
		results = append(results, result)
	}
	if len(results) == 0 {
		http.Error(w, "Select a file.", http.StatusBadRequest)
		return
	}
	if r.Header.Get("Accept") == "application/json" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
		return
	}
	var failures []string
	for _, result := range results {
		if !result.Success {
			failures = append(failures, result.Name)
		}
	}
	if len(failures) == 0 {
		http.Redirect(w, r, "/"+api.EscapePath(directory)+"?result=saved", http.StatusSeeOther)
		return
	}
	page := index.ManagePage{Page: index.BuildPage(s.site(), s.opts.Version, directory, nil, nil, s.opts.Clock.Now(), view), Action: "upload", Error: "Failed: " + strings.Join(failures, ", ")}
	page.Title = "Upload"
	page.Path = folderURL(directory)
	_ = s.managementFields(r, p, &page, directory)
	s.renderManagement(w, page)
}
