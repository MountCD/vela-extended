package server

import (
	"net/http"
	"net/url"

	"go.xchunk.org/vela/api"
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
		"directory":      {title: "Create directory", get: entryAction("directory"), post: entryAction("directory"), limit: 256 << 10},
		"upload":         {title: "Upload", get: entryAction("upload"), post: (*Server).webUpload},
		"rename":         {title: "Rename", get: entryAction("rename"), post: entryAction("rename"), limit: 256 << 10},
		"move":           {title: "Move", get: entryAction("move"), post: entryAction("move"), limit: 256 << 10},
		"metadata":       {title: "Edit metadata", get: entryAction("metadata"), post: entryAction("metadata"), limit: 256 << 10},
		"visibility":     {title: "Change visibility", get: entryAction("visibility"), post: entryAction("visibility"), limit: 256 << 10},
		"directory/edit": {title: "Edit directory", get: entryAction("directory/edit"), post: entryAction("directory/edit"), limit: 256 << 10},
		"bulk":           {title: "Select", post: entryAction("bulk"), limit: 256 << 10},
		"trash":          {title: "Trash", get: entryAction("trash")},
		"trash/delete":   {title: "Move to trash", post: entryAction("trash/delete"), limit: 256 << 10},
		"trash/restore":  {title: "Restore", get: entryAction("trash/restore"), post: entryAction("trash/restore"), limit: 256 << 10},
	}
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

func (s *Server) manage(w http.ResponseWriter, r *http.Request, _ string, a manageAction) {
	p := s.session(r)
	view := s.managementSession(r, p)
	s.htmlHeaders(w.Header(), true)
	if view == nil || !view.Write {
		s.publicError(w, r, http.StatusNotFound, "Not found", "")
		return
	}

	m := &manageRequest{w: w, r: r, p: *p, view: view, form: r.URL.Query()}
	handler := a.get
	if r.Method == http.MethodPost {
		handler = a.post
	}
	if handler == nil || r.Method != http.MethodPost && r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Method == http.MethodPost && a.limit > 0 {
		r.Body = http.MaxBytesReader(w, r.Body, a.limit)
		if !s.sameOrigin(r) || r.ParseForm() != nil || !s.validWebPost(r, r.PostForm.Get("csrf")) {
			http.Error(w, "Invalid form", http.StatusForbidden)
			return
		}
		m.form = r.PostForm
	}
	handler(s, m)
}

func (s *Server) renderManagement(w http.ResponseWriter, page index.ManagePage) {
	if err := s.theme.RenderManage(w, page); err != nil {
		s.log.Error("render management", "error", err)
	}
}
