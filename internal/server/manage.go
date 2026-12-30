package server

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/ids"
	"go.xchunk.org/vela/internal/index"
	"go.xchunk.org/vela/internal/service"
)

// manageAction describes one route below /_vela/.
type manageAction struct {
	title string
	limit int64
	get   func(*Server, *manageRequest)
	post  func(*Server, *manageRequest)
}

type manageRequest struct {
	w    http.ResponseWriter
	r    *http.Request
	p    service.Principal
	view *index.Session
	form url.Values
}

var manageActions map[string]manageAction

func init() {
	manageActions = map[string]manageAction{
		"directory":      {title: "Directory", get: entryAction("directory")},
		"directory/new":  {title: "New directory", get: entryAction("directory/new"), post: entryAction("directory/new"), limit: 64 << 10},
		"upload":         {title: "Upload", get: entryAction("upload"), post: (*Server).webUpload},
		"rename":         {title: "Rename", get: entryAction("rename"), post: entryAction("rename"), limit: 64 << 10},
		"move":           {title: "Move", get: entryAction("move"), post: entryAction("move"), limit: 4 << 20},
		"metadata":       {title: "Edit metadata", get: entryAction("metadata"), post: entryAction("metadata"), limit: 4 << 20},
		"visibility":     {title: "Change visibility", get: entryAction("visibility"), post: entryAction("visibility"), limit: 4 << 20},
		"directory/edit": {title: "Edit directory", get: entryAction("directory/edit"), post: entryAction("directory/edit"), limit: 64 << 10},
		"bulk":           {title: "Select", post: entryAction("bulk"), limit: 4 << 20},
		"trash":          {title: "Trash", get: entryAction("trash")},
		"trash/delete":   {title: "Move to trash", post: entryAction("trash/delete"), limit: 4 << 20},
		"trash/restore":  {title: "Restore", get: entryAction("trash/restore"), post: entryAction("trash/restore"), limit: 64 << 10},
	}
}

func (s *Server) managementSession(r *http.Request, p *service.Principal) *index.Session {
	view := sessionPage(r, p)
	if view != nil && s.opts.WebWrite && p.Scope.Allows(api.ScopeRW) {
		view.Write = true
		view.MaxUpload = s.svc.Info(*p).Limits.MaxUploadBytes
		view.CSRF = s.csrfToken(r)
		view.Visibility = string(s.svc.DefaultVisibility())
		view.Select = r.URL.Query().Get("select") == "1"
		view.All = view.Select && r.URL.Query().Get("all") == "1"
		switch r.URL.Query().Get("result") {
		case "uploaded", "moved", "restored":
			count := r.URL.Query().Get("n")
			if strings.Trim(count, "0123456789") != "" {
				break
			}
			n, err := strconv.Atoi(count)
			if err == nil && n > 0 && n <= 1000000 {
				suffix := " files."
				if n == 1 {
					suffix = " file."
				}
				if r.URL.Query().Get("result") == "moved" {
					suffix = " entries."
					if n == 1 {
						suffix = " entry."
					}
					view.Notice = "Moved " + strconv.Itoa(n) + suffix
				} else if r.URL.Query().Get("result") == "restored" {
					view.Notice = "Restored " + strconv.Itoa(n) + suffix
				} else {
					view.Notice = "Uploaded " + strconv.Itoa(n) + suffix
				}
			}
		case "renamed":
			view.Notice = "Renamed."
		case "saved":
			view.Notice = "Changes saved."
		case "trashed":
			view.Notice = "Moved to trash."
			if id := r.URL.Query().Get("undo"); ids.Valid(id) {
				if _, err := s.svc.TrashGroupInfo(r.Context(), *p, id); err == nil {
					view.Undo = id
				}
			}
		}
	}
	return view
}

func (s *Server) manage(w http.ResponseWriter, r *http.Request, name string, a manageAction) {
	info(r).route = "manage-" + strings.ReplaceAll(name, "/", "-")
	s.htmlHeaders(w.Header(), true)
	if !s.opts.WebAuth {
		w.Header().Set("Vary", "Cookie")
		w.Header().Set("Referrer-Policy", referrerSameOrigin)
	}
	p := s.session(r)
	view := s.managementSession(r, p)
	if view == nil || !view.Write {
		if uploadJSON(r) {
			uploadJSONError(w, http.StatusUnauthorized, "signed_out", "Your session has ended. Sign in and try again.")
			return
		}
		s.manageMissing(w, r)
		return
	}
	var handler func(*Server, *manageRequest)
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		handler = a.get
	case http.MethodPost:
		handler = a.post
	}
	if handler == nil {
		allow := "GET, HEAD, POST"
		if a.post == nil {
			allow = "GET, HEAD"
		} else if a.get == nil {
			allow = "POST"
		}
		w.Header().Set("Allow", allow)
		if uploadJSON(r) {
			uploadJSONError(w, http.StatusMethodNotAllowed, "bad_form", "Method not allowed.")
			return
		}
		s.publicError(w, r, http.StatusMethodNotAllowed, "Method not allowed", "")
		return
	}
	m := &manageRequest{w: w, r: r, p: *p, view: view}
	if r.Method != http.MethodPost {
		m.form = r.URL.Query()
	} else {
		// Reject foreign requests before reading even the first byte of a form.
		if !s.sameOrigin(r) {
			s.manageForbidden(m)
			return
		}
		if a.limit > 0 {
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, a.limit))
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				s.publicError(w, r, http.StatusRequestEntityTooLarge, "Too large", "Select fewer entries and try again.")
				return
			}
			typ, _, parseErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || parseErr != nil || typ != "application/x-www-form-urlencoded" {
				s.badForm(m)
				return
			}
			m.form, err = url.ParseQuery(string(body))
			if err != nil {
				s.badForm(m)
				return
			}
			if !s.validWebPost(r, m.form.Get("csrf")) {
				s.manageForbidden(m)
				return
			}
		}
	}
	handler(s, m)
}

func (s *Server) manageMissing(w http.ResponseWriter, r *http.Request) {
	s.publicError(w, r, http.StatusNotFound, "Not found", "There is nothing at this address.")
}
func (s *Server) manageForbidden(m *manageRequest) {
	if uploadJSON(m.r) {
		uploadJSONError(m.w, http.StatusForbidden, "bad_form", "Submit this form from Vela's own pages.")
		return
	}
	s.publicError(m.w, m.r, http.StatusForbidden, "Forbidden", "Submit this form from Vela's own pages.")
}
func (s *Server) badForm(m *manageRequest) {
	if uploadJSON(m.r) {
		uploadJSONError(m.w, http.StatusBadRequest, "bad_form", "The form could not be read.")
		return
	}
	s.publicError(m.w, m.r, http.StatusBadRequest, "Bad request", "The form could not be read.")
}

func (s *Server) redirectResult(m *manageRequest, directory, result string, n int, undo string) {
	prefix, err := api.CleanPrefix(directory)
	if err != nil {
		s.manageMissing(m.w, m.r)
		return
	}
	target := folderURL(prefix)
	if m.r.Method != http.MethodPost {
		target = "/" + api.EscapePath(prefix)
		q := url.Values{}
		for _, key := range []string{"select", "all", "result", "n", "undo"} {
			if m.form.Has(key) {
				q.Set(key, m.form.Get(key))
			}
		}
		if len(q) > 0 {
			target += "?" + q.Encode()
		}
	} else {
		if result != "" {
			target += "&result=" + url.QueryEscape(result)
		}
		if n > 0 && n <= 1000000 {
			target += "&n=" + strconv.Itoa(n)
		}
		if ids.Valid(undo) {
			target += "&undo=" + url.QueryEscape(undo)
		}
	}
	// #nosec G710 -- local path with escaped query and validated segments.
	http.Redirect(m.w, m.r, target, http.StatusSeeOther)
}

func (s *Server) renderManagement(w http.ResponseWriter, page index.ManagePage) {
	if err := s.theme.RenderManage(w, page); err != nil {
		s.log.Error("render management", "error", err)
	}
}

func managementActions(view *index.Session, p *service.Principal) func(string) index.Actions {
	if view == nil || !view.Write || p == nil || !p.Scope.Allows(api.ScopeRW) {
		return nil
	}
	return func(path string) index.Actions {
		if !api.IsWithin(path, p.Prefix) {
			return index.Actions{}
		}
		change := path != "" && path != p.Prefix
		directory := path == "" || strings.HasSuffix(path, "/")
		return index.Actions{Open: true, Download: !directory, Rename: change, Move: change, Trash: change,
			EditMetadata: !directory, EditVisibility: true, EditDirectory: directory && (path != "" || p.Scope == api.ScopeAdmin),
			Upload: true, NewDirectory: true, Select: true, Drop: true}
	}
}
