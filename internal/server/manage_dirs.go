package server

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/index"
	"go.xchunk.org/vela/internal/service"
)

func folderURL(directory string) string {
	return "/_vela/directory?path=" + url.QueryEscape(directory)
}

func (s *Server) renderFolder(m *manageRequest, directory string) {
	w, view := m.w, m.view
	hasContent, err := s.directoryHasContent(m.r, &m.p, directory)
	if err != nil {
		s.manageLookupFailure(m, err)
		return
	}
	if hasContent {
		s.redirectResult(m, directory, "", 0, "")
		return
	}
	page := index.BuildPage(s.site(), s.opts.Version, directory, nil, nil, s.opts.Clock.Now(), view, managementActions(view, &m.p))
	// Once a visible ancestor has content, its parents also have a visible child.
	prefix := directory
	for i := len(page.Breadcrumbs) - 1; i >= 0; i-- {
		if i < len(page.Breadcrumbs)-1 {
			prefix = api.ParentPrefix(prefix)
			if !api.IsWithin(prefix, m.p.Prefix) {
				break
			}
			hasContent, err = s.directoryHasContent(m.r, &m.p, prefix)
			if err != nil {
				s.manageLookupFailure(m, err)
				return
			}
			if hasContent {
				break
			}
		}
		page.Breadcrumbs[i].URL = folderURL(prefix)
	}
	if len(page.Breadcrumbs) > 1 {
		page.Parent = page.Breadcrumbs[len(page.Breadcrumbs)-2].URL
	}
	if err := s.theme.RenderIndex(w, page); err != nil {
		s.log.Error("render directory", "error", err)
	}
}

func (s *Server) directoryHasContent(r *http.Request, p *service.Principal, prefix string) (bool, error) {
	listing, err := s.svc.IndexFor(r.Context(), prefix, p)
	if errors.Is(err, service.ErrNotFound) {
		return false, nil
	}
	return len(listing.Files) > 0 || len(listing.Dirs) > 0, err
}

func (s *Server) checkNewDirectory(r *http.Request, p service.Principal, prefix string) error {
	object, err := s.svc.Stat(r.Context(), p, strings.TrimSuffix(prefix, "/"))
	if err == nil && !object.Expired {
		return requestError(service.ErrConflict, "A file with this name already exists.")
	}
	if err != nil && !errors.Is(err, service.ErrNotFound) {
		return err
	}
	hasContent, err := s.directoryHasContent(r, &p, prefix)
	if err != nil {
		return err
	}
	if hasContent {
		return requestError(service.ErrConflict, "A directory with this name already exists.")
	}
	return nil
}
