package server

import (
	"net/http"
	"strconv"

	"go.xchunk.org/vela/internal/index"
	"go.xchunk.org/vela/internal/service"
)

func (s *Server) trashFields(r *http.Request, p service.Principal, page *index.ManagePage) error {
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	groups, next, err := s.svc.ListTrashGroups(r.Context(), p, before, 100)
	if err != nil {
		return err
	}
	page.TrashBefore, page.TrashNext = before, next
	for _, g := range groups {
		name := g.Path
		if name == "" {
			name = "Selected items"
		}
		page.Groups = append(page.Groups, index.Group{ID: g.ID, Name: name, Count: g.Count, DeletedAt: g.DeletedAt})
	}
	return nil
}
