package service

import (
	"context"
	"slices"

	"go.xchunk.org/vela/api"
)

// BatchPatch applies one patch to each selected object. Tag additions and
// removals are mutually exclusive with a replacement.
type BatchPatch struct {
	Patch               api.ObjectPatch
	AddTags, RemoveTags []string
	// SelectionVersion optionally binds the write to the objects shown by a form.
	SelectionVersion string
}

// PatchBatch validates and applies a selection in one transaction. Directory
// selections include their descendants. Content detection needs a separate
// blob read and is available through Patch for individual objects.
func (s *Service) PatchBatch(ctx context.Context, p Principal, paths []string, batch BatchPatch) (int, error) {
	if err := p.require(api.ScopeRW); err != nil {
		return 0, err
	}
	patch := batch.Patch
	if patch.ContentType.Set {
		return 0, invalidf("content type requires a single object")
	}
	add, err := api.NormalizeTags(batch.AddTags)
	if err != nil {
		return 0, invalidf("%v", err)
	}
	remove, err := api.NormalizeTags(batch.RemoveTags)
	if err != nil {
		return 0, invalidf("%v", err)
	}
	if len(add)+len(remove) > 0 && (patch.Tags.Set || (len(add) != 0 && len(remove) != 0)) {
		return 0, invalidf("choose one tag operation")
	}
	if patch.IsEmpty() && len(add)+len(remove) == 0 {
		return 0, invalidf("no changes selected")
	}
	meta, err := s.patchMeta(patch)
	if err != nil {
		return 0, err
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
		objects, _, err := selection(ctx, w, p, paths)
		if err != nil {
			return err
		}
		if batch.SelectionVersion != "" && batch.SelectionVersion != selectionVersion(objects) {
			return newErr(ErrPreconditionFailed, nil, "selection changed")
		}
		now := s.now()
		for _, o := range objects {
			if len(add)+len(remove) > 0 {
				tags := slices.DeleteFunc(slices.Clone(o.Tags), func(tag string) bool {
					return slices.Contains(remove, tag)
				})
				tags, err = api.NormalizeTags(append(tags, add...))
				if err != nil {
					return invalidf("%v", err)
				}
				o.Tags = tags
			}
			s.applyPatch(&o, patch, meta, nil, now)
			if err := w.UpdateObject(ctx, o); err != nil {
				return err
			}
		}
		count = len(objects)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}
