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
		page.Trash.Groups = append(page.Trash.Groups, trashGroupView(p, g))
	}
	return nil
}

func trashGroupView(p service.Principal, g service.TrashGroup) index.Group {
	name := api.BaseName(g.Path)
	if g.Kind == "directory" {
		// A group can retain only files below a narrower key prefix.
		if p.Covers(g.Path) {
			name += "/"
		} else {
			name = "Directory"
		}
	}
	if g.Kind == "selection" {
		name = fmt.Sprintf("%d selected entries", g.Count)
	}
	location := "/" + g.Base
	if !p.Covers(g.Base) {
		location = "/" + p.Prefix
	}
	return index.Group{ID: g.ID, Name: name, Location: location, Count: g.Count, DeletedAt: g.DeletedAt}
}
