package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/domain"
)

// selection resolves paths for counting or in a write transaction. A trailing slash selects
// a subtree. Reject overlaps so each object is mutated exactly once.
func selection(ctx context.Context, w Reader, p Principal, paths []string) ([]domain.Object, string, error) {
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
			tree, err := w.ObjectsUnder(ctx, path)
			if err != nil {
				return nil, "", err
			}
			if len(tree) == 0 {
				if p.Web && len(paths) > 1 {
					return nil, "", newErr(ErrNotFound, map[string]any{"missing_selection": path}, "directory not found")
				}
				return nil, "", notFoundf("directory not found")
			}
			objects = append(objects, tree...)
			continue
		}
		o, err := w.ObjectByPath(ctx, path)
		if isNotFound(err) {
			if p.Web && len(paths) > 1 {
				return nil, "", newErr(ErrNotFound, map[string]any{"missing_selection": path}, "object not found")
			}
			return nil, "", notFoundf("object not found")
		}
		if err != nil {
			return nil, "", err
		}
		objects = append(objects, o)
	}
	return objects, base, nil
}

// CountSelection counts the objects affected by a batch without changing them.
func (s *Service) CountSelection(ctx context.Context, p Principal, paths []string) (int, error) {
	if err := p.require(api.ScopeRW); err != nil {
		return 0, err
	}
	objects, _, err := selection(ctx, s.store, p, paths)
	return len(objects), err
}

// SelectionVisibility returns the count, common visibility (empty for mixed selections),
// and a version identifying the objects shown by the form.
func (s *Service) SelectionVisibility(ctx context.Context, p Principal, paths []string) (int, api.Visibility, string, error) {
	if err := p.require(api.ScopeRW); err != nil {
		return 0, "", "", err
	}
	objects, _, err := selection(ctx, s.store, p, paths)
	if err != nil {
		return 0, "", "", err
	}
	common := objects[0].Visibility
	for _, obj := range objects[1:] {
		if obj.Visibility != common {
			common = ""
			break
		}
	}
	return len(objects), common, selectionVersion(objects), nil
}

// Selection resolves entries in request order and each subtree in path order.
// Bind the form to each identity and revision, including in-place overwrites.
func selectionVersion(objects []domain.Object) string {
	hash := sha256.New()
	for _, obj := range objects {
		hash.Write([]byte(obj.ID))
		hash.Write([]byte{0})
		hash.Write([]byte(strconv.FormatInt(obj.Revision, 10)))
		hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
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
		p, err := s.current(ctx, w, p)
		if err != nil {
			return err
		}
		if err := p.require(api.ScopeRW); err != nil {
			return err
		}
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
func (s *Service) ListTrashGroups(ctx context.Context, p Principal, before int64, limit int) ([]TrashGroup, int64, error) {
	if err := p.require(api.ScopeRW); err != nil {
		return nil, 0, err
	}
	if limit < 1 || limit > MaxListLimit {
		return nil, 0, invalidf("invalid trash group limit")
	}
	groups, err := s.store.ListTrashGroups(ctx, p.Prefix, before, limit+1)
	if err != nil {
		return nil, 0, err
	}
	var next int64
	if len(groups) > limit {
		groups = groups[:limit]
		next = groups[limit-1].Seq
	}
	for i := range groups {
		g := &groups[i]
		normalizeGroup(g)
	}
	return groups, next, nil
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
		if err := p.checkPath(dest); err != nil {
			return 0, err
		}
	}
	var count int
	err = s.store.Update(ctx, func(w Writer) error {
		p, err := s.current(ctx, w, p)
		if err != nil {
			return err
		}
		if err := p.require(api.ScopeRW); err != nil {
			return err
		}
		if destination != "" {
			if err := p.checkPath(dest); err != nil {
				return err
			}
		}
		entries, err := s.groupEntries(ctx, w, p, id)
		if err != nil {
			return err
		}
		now := s.now()
		for _, e := range entries {
			var target string
			if destination != "" {
				target, err = api.CleanObjectPath(dest + strings.TrimPrefix(e.Object.Path, e.GroupBase))
				if err != nil {
					return pathError(err)
				}
				if err := p.checkPath(target); err != nil {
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

func (s *Service) groupEntries(ctx context.Context, r Reader, p Principal, id string) ([]domain.TrashEntry, error) {
	entries, err := r.TrashGroup(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		entry, err := s.trashEntryFor(ctx, r, p, id)
		if err != nil {
			return nil, err
		}
		if entry.GroupID != "" {
			return nil, notFoundf("group not found")
		}
		entry.GroupBase = api.ParentPrefix(entry.Object.Path)
		entries = []domain.TrashEntry{entry}
	}
	for _, e := range entries {
		if p.checkPath(e.Object.Path) != nil {
			return nil, notFoundf("group not found")
		}
	}
	return entries, nil
}

// TrashGroupInfo checks every remaining member before disclosing a group.
func (s *Service) TrashGroupInfo(ctx context.Context, p Principal, id string) (TrashGroup, error) {
	if err := p.require(api.ScopeRW); err != nil {
		return TrashGroup{}, err
	}
	entries, err := s.groupEntries(ctx, s.store, p, id)
	if err != nil {
		return TrashGroup{}, err
	}
	first := entries[0]
	g := TrashGroup{ID: id, Base: first.GroupBase, Kind: first.GroupKind, Path: first.Object.Path, Count: len(entries), DeletedAt: first.DeletedAt}
	normalizeGroup(&g)
	return g, nil
}

func normalizeGroup(g *TrashGroup) {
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
