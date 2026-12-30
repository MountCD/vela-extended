package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/domain"
)

// CheckHomesPrefix rejects a configuration that would change an existing namespace.
func (s *Service) CheckHomesPrefix(ctx context.Context) error {
	root, err := s.store.HomesPrefix(ctx)
	if err != nil {
		return err
	}
	return s.checkHomesPrefix(root)
}

func (s *Service) checkHomesPrefix(root string) error {
	if root != "" && root != s.opts.HomesPrefix {
		return fmt.Errorf("the homes directory is already %s; it cannot be changed", root)
	}
	return nil
}

// EnsureAccount provisions an identity and its personal space atomically.
func (s *Service) EnsureAccount(ctx context.Context, issuer, subject, name string) (domain.Account, error) {
	var account domain.Account
	err := s.store.Update(ctx, func(w Writer) error {
		existing, err := w.AccountByIdentity(ctx, issuer, subject)
		if err == nil {
			account = existing
			if account.Name == name {
				return nil
			}
			account.Name = name
			account.UpdatedAt = s.now()
			return w.UpdateAccountName(ctx, account.ID, name, account.UpdatedAt)
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		root, err := w.HomesPrefix(ctx)
		if err != nil {
			return err
		}
		// Another server may have claimed a different root since startup.
		if err := s.checkHomesPrefix(root); err != nil {
			return err
		}
		if root == "" {
			root = s.opts.HomesPrefix
			if err := claimHomes(ctx, w, root); err != nil {
				return err
			}
		}
		now := s.now()
		account = domain.Account{ID: s.ids.New(), Issuer: issuer, Subject: subject, Name: name, CreatedAt: now, UpdatedAt: now}
		if err := w.InsertAccount(ctx, account); err != nil {
			return err
		}
		return w.InsertSpace(ctx, domain.Space{Prefix: root + account.ID + "/", Kind: "personal", AccountID: account.ID, CreatedAt: now})
	})
	if err != nil {
		return domain.Account{}, err
	}
	return account, nil
}

func claimHomes(ctx context.Context, w Writer, root string) error {
	conflict := newErr(ErrConflict, nil, "%s is already in use; set VELA_HOMES_PREFIX to an unused directory", root)
	rootPath := strings.TrimSuffix(root, "/")
	path, err := w.FirstExisting(ctx, []string{rootPath})
	if err != nil {
		return err
	}
	if path != "" {
		return conflict
	}
	path, err = w.FirstUnder(ctx, root)
	if err != nil {
		return err
	}
	if path != "" {
		return conflict
	}
	// A file at the root path falls outside the range starting at root/.
	for _, query := range []domain.TrashQuery{{Path: rootPath, Limit: 1}, {Prefix: root, Limit: 1}} {
		trash, err := w.ListTrash(ctx, query)
		if err != nil {
			return err
		}
		if len(trash) > 0 {
			return conflict
		}
	}
	dirs, err := w.SavedDirectoriesWithin(ctx, root)
	if err != nil {
		return err
	}
	if len(dirs) > 0 {
		return conflict
	}
	deleted, err := w.DirectoryTrashWithin(ctx, root)
	if err != nil {
		return err
	}
	if len(deleted) > 0 {
		return conflict
	}
	policies, err := w.DirPolicies(ctx)
	if err != nil {
		return err
	}
	for _, policy := range policies {
		if api.IsWithin(policy.Prefix, root) {
			return conflict
		}
	}
	spaces, err := w.SpacesOverlapping(ctx, root)
	if err != nil {
		return err
	}
	if len(spaces) > 0 {
		return conflict
	}
	return w.SetHomesPrefix(ctx, root)
}
