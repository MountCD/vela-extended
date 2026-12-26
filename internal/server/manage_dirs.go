package server

import (
	"errors"
	"net/url"

	"go.xchunk.org/vela/internal/index"
	"go.xchunk.org/vela/internal/service"
)

func folderURL(directory string) string {
	return "/_vela/directory?path=" + url.QueryEscape(directory)
}

func (s *Server) renderFolder(m *manageRequest, directory string) {
	w, r, view := m.w, m.r, m.view
	listing, err := s.svc.IndexFor(r.Context(), directory, s.session(r))
	if err == nil && (len(listing.Files) > 0 || len(listing.Dirs) > 0) {
		s.redirectResult(m, directory, "", 0, "")
		return
	}
	if err != nil && !errors.Is(err, service.ErrNotFound) {
		s.manageLookupFailure(m, err)
		return
	}
	page := index.BuildPage(s.site(), s.opts.Version, directory, nil, nil, s.opts.Clock.Now(), view, managementActions(view, &m.p))
	if err := s.theme.RenderIndex(w, page); err != nil {
		s.log.Error("render directory", "error", err)
	}
}
