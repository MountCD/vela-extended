package server

import (
	"errors"
	"net/http"
	"net/url"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/index"
	"go.xchunk.org/vela/internal/service"
)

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
		// #nosec G710 -- local path with escaped query and validated segments.
		http.Redirect(w, r, target, http.StatusSeeOther)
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
