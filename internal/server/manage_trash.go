package server

import (
	"fmt"
	"net/http"
	"strconv"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/index"
	"go.xchunk.org/vela/internal/service"
)

func (s *Server) trashFields(r *http.Request, p service.Principal, page *index.ManagePage) error {
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	groups, next, err := s.svc.ListTrashGroups(r.Context(), p, before, 100)
	if err != nil {
		return err
	}
	page.Trash = &index.TrashView{Before: before, Next: next}
	for _, g := range groups {
		row := trashGroupView(g)
		if !p.Covers(g.Base) {
			row.Location = "/" + p.Prefix
		}
		page.Trash.Groups = append(page.Trash.Groups, row)
	}
	return nil
}

func trashGroupView(g service.TrashGroup) index.Group {
	name := api.BaseName(g.Path)
	if g.Kind == "directory" {
		name += "/"
	}
	if g.Kind == "selection" {
		name = fmt.Sprintf("%d selected entries", g.Count)
	}
	location := "/" + g.Base
	return index.Group{ID: g.ID, Name: name, Location: location, Count: g.Count, DeletedAt: g.DeletedAt}
}
