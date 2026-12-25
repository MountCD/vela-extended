package service

import (
	"context"
	"strings"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/domain"
)

// selection resolves paths in the write transaction. A trailing slash selects
// a subtree. Reject overlaps so each object is mutated exactly once.
func selection(ctx context.Context, w Writer, p Principal, paths []string) ([]domain.Object, string, error) {
	if len(paths) == 0 || len(paths) > MaxListLimit {
		return nil, "", invalidf("invalid selection size")
	}
	var objects []domain.Object
	var base string
	seen := make(map[string]bool)
	for i, raw := range paths {
		path, dir, err := api.CleanPath(raw)
		if err != nil {
			return nil, "", pathError(err)
		}
		if path == "" {
			return nil, "", invalidf("cannot select root")
		}
		if err := p.checkPath(path); err != nil {
			return nil, "", err
		}
		if i == 0 {
			base = api.ParentPrefix(path)
		} else if api.ParentPrefix(path) != base {
			return nil, "", invalidf("select entries from one directory")
		}
		if seen[path] {
			return nil, "", invalidf("duplicate selection")
		}
		seen[path] = true
		if dir {
			if p.UserID != "" && p.ForPath(path).Prefix == path {
				return nil, "", newErr(ErrForbidden, nil, "cannot remove a space or share root")
			}
			tree, err := w.ObjectsUnder(ctx, path)
			if err != nil {
				return nil, "", err
			}
			if len(tree) == 0 {
				return nil, "", notFoundf("directory not found")
			}
			objects = append(objects, tree...)
			continue
		}
		o, err := w.ObjectByPath(ctx, path)
		if isNotFound(err) {
			return nil, "", notFoundf("object not found")
		}
		if err != nil {
			return nil, "", err
		}
		objects = append(objects, o)
	}
	return objects, base, nil
}

// TrashGroup summarizes one deletion. Path names its file or directory.
type TrashGroup = domain.TrashGroup

// TrashBatch moves a selection into one restorable group.
func (s *Service) TrashBatch(ctx context.Context, p Principal, paths []string) (TrashGroup, error) {
	if err := p.require(api.ScopeRW); err != nil {
		return TrashGroup{}, err
	}
	group := TrashGroup{ID: s.ids.New(), Kind: "selection", DeletedAt: s.now()}
	err := s.store.Update(ctx, func(w Writer) error {
		objects, base, err := selection(ctx, w, p, paths)
		if err != nil {
			return err
		}
		group.Base, group.Count = base, len(objects)
		if len(paths) == 1 {
			group.Path, _, _ = api.CleanPath(paths[0])
			group.Kind = "file"
			if strings.HasSuffix(group.Path, "/") {
				group.Kind = "directory"
			}
		}
		for _, o := range objects {
			if err := checkWrite(ctx, w, p, o.Path); err != nil {
				return err
			}
			entry := domain.TrashEntry{ID: s.ids.New(), Object: o, DeletedBy: p.KeyID, DeletedAt: group.DeletedAt,
				GroupID: group.ID, GroupBase: base, GroupKind: group.Kind}
			if _, err := insertTrash(ctx, w, entry); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return TrashGroup{}, err
	}
	return group, nil
}

// ListTrashGroups lists complete groups and legacy single entries.
func (s *Service) ListTrashGroups(ctx context.Context, p Principal) ([]TrashGroup, error) {
	if err := p.require(api.ScopeRW); err != nil {
		return nil, err
	}
	within := p.Prefix
	if p.UserID != "" {
		within = ""
	}
	groups, err := s.store.ListTrashGroups(ctx, within)
	if err != nil {
		return nil, err
	}
	if p.UserID != "" {
		visible := groups[:0]
		for _, group := range groups {
			entries, err := s.store.TrashGroup(ctx, group.ID)
			if err != nil {
				return nil, err
			}
			if len(entries) == 0 && group.Kind == "" {
				entries = []domain.TrashEntry{{Object: domain.Object{Path: group.Path}}}
			}
			if len(entries) != group.Count {
				continue
			}
			allowed := true
			for _, entry := range entries {
				path := entry.Object.Path
				scoped := p.ForPath(path)
				if scoped.checkPath(path) != nil || scoped.require(api.ScopeRW) != nil {
					allowed = false
					break
				}
			}
			if allowed {
				visible = append(visible, group)
			}
		}
		groups = visible
	}
	for i := range groups {
		g := &groups[i]
		switch g.Kind {
		case "":
			g.Kind, g.Base = "file", api.ParentPrefix(g.Path)
		case "selection":
			g.Path = ""
		case "directory":
			name, _, _ := strings.Cut(strings.TrimPrefix(g.Path, g.Base), "/")
			g.Path = g.Base + name + "/"
		}
	}
	return groups, err
}

// RestoreGroup restores all remaining members atomically. An empty destination
// preserves original paths. Otherwise it replaces their shared parent.
func (s *Service) RestoreGroup(ctx context.Context, p Principal, id, destination string) (int, error) {
	if err := p.require(api.ScopeRW); err != nil {
		return 0, err
	}
	dest, err := api.CleanPrefix(destination)
	if err != nil {
		return 0, pathError(err)
	}
	if destination != "" {
		if err := p.ForPath(dest).checkPath(dest); err != nil {
			return 0, err
		}
	}
	var count int
	err = s.store.Update(ctx, func(w Writer) error {
		entries, err := w.TrashGroup(ctx, id)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			entry, err := w.TrashByID(ctx, id)
			if isNotFound(err) {
				return notFoundf("group not found")
			}
			if err != nil {
				return err
			}
			if entry.GroupID != "" {
				return notFoundf("group not found")
			}
			entry.GroupBase = api.ParentPrefix(entry.Object.Path)
			entries = []domain.TrashEntry{entry}
		}
		for _, e := range entries {
			if checkWrite(ctx, w, p, e.Object.Path) != nil {
				return notFoundf("group not found")
			}
		}
		now := s.now()
		for _, e := range entries {
			var target string
			if destination != "" {
				target, err = api.CleanObjectPath(dest + strings.TrimPrefix(e.Object.Path, e.GroupBase))
				if err != nil {
					return pathError(err)
				}
				if err := p.ForPath(target).checkPath(target); err != nil {
					return err
				}
			}
			if _, err := s.restoreEntry(ctx, w, p, e, target, false, now); err != nil {
				return err
			}
		}
		count = len(entries)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}
