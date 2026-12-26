package service

import (
	"context"
	"errors"
	"sort"
	"strings"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/domain"
)

// maxReportedConflicts caps details.conflicts in a failed recursive move.
const maxReportedConflicts = 100

// Move renames or moves an object, or with Recursive every object under a
// prefix, in one transaction. Objects keep their IDs, so signed links keep
// working; public URLs change.
func (s *Service) Move(ctx context.Context, p Principal, req api.MoveRequest) (int, error) {
	out, err := s.MoveWithPolicies(ctx, p, req)
	return out.Moved, err
}

// MoveWithPolicies atomically renames objects and recursive directory rules.
func (s *Service) MoveWithPolicies(ctx context.Context, p Principal, req api.MoveRequest) (api.MoveResponse, error) {
	return s.moveRequests(ctx, p, []api.MoveRequest{req}, MoveOptions{})
}

// MoveOptions controls preconditions for a batch.
type MoveOptions struct {
	Expect Precondition
	// Rename requires an unoccupied destination name, even for a directory.
	Rename bool
}

// MoveBatch moves a selection without overwriting existing objects. A conflict
// in any request rolls back earlier moves and their directory policies.
func (s *Service) MoveBatch(ctx context.Context, p Principal, requests []api.MoveRequest, opts MoveOptions) (api.MoveResponse, error) {
	if len(requests) == 0 || len(requests) > MaxListLimit {
		return api.MoveResponse{}, invalidf("invalid selection size")
	}
	if opts.Rename && len(requests) != 1 {
		return api.MoveResponse{}, invalidf("rename requires one entry")
	}
	if opts.Expect != (Precondition{}) && (len(requests) != 1 || requests[0].Recursive) {
		return api.MoveResponse{}, invalidf("a precondition requires a single non-recursive move")
	}
	for _, req := range requests {
		if req.Overwrite {
			return api.MoveResponse{}, invalidf("batch overwrite is disabled")
		}
	}
	return s.moveRequests(ctx, p, requests, opts)
}

func (s *Service) moveRequests(ctx context.Context, p Principal, requests []api.MoveRequest, opts MoveOptions) (api.MoveResponse, error) {
	if err := p.require(api.ScopeRW); err != nil {
		return api.MoveResponse{}, err
	}
	var total api.MoveResponse
	err := s.store.Update(ctx, func(w Writer) error {
		p, err := s.current(ctx, w, p)
		if err != nil {
			return err
		}
		if err := p.require(api.ScopeRW); err != nil {
			return err
		}
		for _, req := range requests {
			result, err := s.moveOne(ctx, w, p, req, opts)
			if err != nil {
				return err
			}
			total.Moved += result.Moved
			total.PoliciesMoved += result.PoliciesMoved
		}
		return nil
	})
	if err != nil {
		return api.MoveResponse{}, err
	}
	if total.PoliciesMoved != 0 {
		s.invalidateDirs()
	}
	return total, nil
}

func (s *Service) moveOne(ctx context.Context, w Writer, p Principal, req api.MoveRequest, opts MoveOptions) (api.MoveResponse, error) {
	if req.Recursive {
		return s.moveTree(ctx, w, p, req, opts.Rename)
	}
	from, err := api.CleanObjectPath(req.From)
	if err != nil {
		return api.MoveResponse{}, pathError(err)
	}
	to, err := api.CleanObjectPath(req.To)
	if err != nil {
		return api.MoveResponse{}, pathError(err)
	}
	if err := p.checkPath(from); err != nil {
		return api.MoveResponse{}, err
	}
	if err := p.checkPath(to); err != nil {
		return api.MoveResponse{}, err
	}
	if from == to {
		return api.MoveResponse{}, invalidf("source and destination are the same: %s", from)
	}
	now := s.now()
	o, err := w.ObjectByPath(ctx, from)
	if isNotFound(err) {
		return api.MoveResponse{}, notFoundf("object not found: %s", from)
	}
	if err != nil {
		return api.MoveResponse{}, err
	}
	if err := opts.Expect.check(o); err != nil {
		return api.MoveResponse{}, err
	}
	if err := s.clearTarget(ctx, w, p, to, req.Overwrite, now); err != nil {
		return api.MoveResponse{}, err
	}
	// The source vacates its path, so moving "a" to "a/b" is legal.
	if err := checkConflicts(ctx, w, to, map[string]bool{from: true}); err != nil {
		return api.MoveResponse{}, err
	}
	o.Path = to
	o.UpdatedAt = now
	o.Revision++
	return api.MoveResponse{Moved: 1}, w.UpdateObject(ctx, o)
}

func (s *Service) moveTree(ctx context.Context, w Writer, p Principal, req api.MoveRequest, rename bool) (api.MoveResponse, error) {
	from, err := api.CleanPrefix(req.From)
	if err != nil {
		return api.MoveResponse{}, pathError(err)
	}
	to, err := api.CleanPrefix(req.To)
	if err != nil {
		return api.MoveResponse{}, pathError(err)
	}
	if from == "" {
		return api.MoveResponse{}, invalidf("cannot move the root directory")
	}
	if from == to {
		return api.MoveResponse{}, invalidf("source and destination are the same: %s", from)
	}
	if api.IsWithin(to, from) {
		return api.MoveResponse{}, invalidf("cannot move %s into itself (%s)", from, to)
	}
	if err := p.checkPath(from); err != nil {
		return api.MoveResponse{}, err
	}
	if err := p.checkPath(to); err != nil {
		return api.MoveResponse{}, err
	}

	now := s.now()
	if rename {
		// A concurrent upload can occupy the name after the form was checked.
		file, err := w.FirstExisting(ctx, []string{strings.TrimSuffix(to, "/")})
		if err != nil {
			return api.MoveResponse{}, err
		}
		if file != "" {
			return api.MoveResponse{}, newErr(ErrConflict, nil, "A file with this name already exists.")
		}
		listing, err := w.ListObjects(ctx, domain.ListQuery{Prefix: to, Recursive: true, LiveAt: now, Limit: 1})
		if err != nil {
			return api.MoveResponse{}, err
		}
		if len(listing.Objects) > 0 {
			return api.MoveResponse{}, newErr(ErrConflict, nil, "A directory with this name already exists.")
		}
	}
	out := api.MoveResponse{}
	objs, err := w.ObjectsUnder(ctx, from)
	if err != nil {
		return api.MoveResponse{}, err
	}
	policies, err := w.DirPolicies(ctx)
	if err != nil {
		return api.MoveResponse{}, err
	}
	var movingPolicies []api.DirPolicy
	var destinationPolicies []string
	for _, rule := range policies {
		switch {
		case strings.HasPrefix(rule.Prefix, from):
			moved := rule
			moved.Prefix = to + strings.TrimPrefix(rule.Prefix, from)
			clean, err := api.CleanPrefix(moved.Prefix)
			if err != nil {
				return api.MoveResponse{}, pathError(err)
			}
			if clean != moved.Prefix {
				return api.MoveResponse{}, invalidf("destination policy prefix is not normalized")
			}
			if moved.Prefix == "" {
				if err := p.require(api.ScopeAdmin); err != nil {
					return api.MoveResponse{}, err
				}
			}
			if err := validateDirPolicy(moved); err != nil {
				return api.MoveResponse{}, err
			}
			movingPolicies = append(movingPolicies, moved)
		case api.IsWithin(rule.Prefix, to):
			destinationPolicies = append(destinationPolicies, rule.Prefix)
		}
	}
	if len(objs) == 0 && len(movingPolicies) == 0 {
		return api.MoveResponse{}, notFoundf("no objects or directory policies under %s", from)
	}
	if len(destinationPolicies) > 0 && !req.Overwrite {
		return api.MoveResponse{}, newErr(ErrConflict, map[string]any{"conflicting_policies": capList(destinationPolicies)}, "destination directory policies already exist; use overwrite")
	}
	// A move can delete the root rule without mapping a source rule onto it.
	// Root mutations must retain the same admin boundary as directory CRUD.
	if req.Overwrite {
		for _, prefix := range destinationPolicies {
			if prefix == "" {
				if err := p.require(api.ScopeAdmin); err != nil {
					return api.MoveResponse{}, err
				}
			}
		}
	}
	moving := make(map[string]bool, len(objs))
	for _, o := range objs {
		moving[o.Path] = true
	}
	targets := make([]string, len(objs))
	var occupied, conflicts []string
	for i, o := range objs {
		np := to + o.Path[len(from):]
		// Re-validate: the new path may be too long or start with a
		// reserved name when moving to the root.
		if clean, err := api.CleanObjectPath(np); err != nil || clean != np {
			if err == nil {
				err = &api.PathError{Path: np, Reason: "not normalized"}
			}
			return api.MoveResponse{}, pathError(err)
		}
		targets[i] = np
		if !moving[np] {
			if _, err := w.ObjectByPath(ctx, np); err == nil {
				occupied = append(occupied, np)
				continue
			} else if !isNotFound(err) {
				return api.MoveResponse{}, err
			}
		}
		if err := checkConflicts(ctx, w, np, moving); err != nil {
			if errors.Is(err, ErrPathConflict) {
				conflicts = append(conflicts, np)
				continue
			}
			return api.MoveResponse{}, err
		}
	}
	if len(conflicts) > 0 {
		return api.MoveResponse{}, newErr(ErrPathConflict, map[string]any{"conflicts": capList(conflicts)},
			"%d destination path(s) conflict with existing files or directories", len(conflicts))
	}
	if len(occupied) > 0 && !req.Overwrite {
		return api.MoveResponse{}, newErr(ErrAlreadyExists, map[string]any{"conflicts": capList(occupied)},
			"%d destination path(s) already exist; use overwrite", len(occupied))
	}
	for _, path := range occupied {
		o, err := w.ObjectByPath(ctx, path)
		if err != nil {
			return api.MoveResponse{}, err
		}
		if _, err := s.trashObject(ctx, w, o, p.KeyID, now); err != nil {
			return api.MoveResponse{}, err
		}
	}
	// Two phases, because a moved object's new path may equal another
	// moved object's old path (a/b/ -> a/ maps a/b/b/c onto a/b/c while
	// a/b/c itself moves to a/c). Parking every object on a unique
	// placeholder path first keeps the UNIQUE(path) index satisfied.
	for _, o := range objs {
		o.Path = "\x00moving/" + o.ID
		if err := w.UpdateObject(ctx, o); err != nil {
			return api.MoveResponse{}, err
		}
	}
	for i, o := range objs {
		o.Path = targets[i]
		o.UpdatedAt = now
		o.Revision++
		if err := w.UpdateObject(ctx, o); err != nil {
			return api.MoveResponse{}, err
		}
	}
	// Remove source names before insertion to support moves to an ancestor.
	for _, rule := range policies {
		if strings.HasPrefix(rule.Prefix, from) {
			if err := w.DeleteDirPolicy(ctx, rule.Prefix); err != nil {
				return api.MoveResponse{}, err
			}
		}
	}
	if req.Overwrite {
		for _, prefix := range destinationPolicies {
			if err := w.DeleteDirPolicy(ctx, prefix); err != nil {
				return api.MoveResponse{}, err
			}
		}
	}
	for _, rule := range movingPolicies {
		rule.Revision++
		rule.UpdatedAt = now
		if err := w.PutDirPolicy(ctx, rule); err != nil {
			return api.MoveResponse{}, err
		}
	}
	out.Moved, out.PoliciesMoved = len(objs), len(movingPolicies)
	return out, nil
}

func capList(paths []string) []string {
	sort.Strings(paths)
	if len(paths) > maxReportedConflicts {
		return paths[:maxReportedConflicts]
	}
	return paths
}
