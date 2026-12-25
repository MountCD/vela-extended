package service

import (
	"context"
	"strings"

	"go.xchunk.org/vela/api"
	"go.xchunk.org/vela/internal/domain"
)

// Grant identifies one shared subtree and its effective role.
type Grant = domain.Grant

// Account resolves a verified issuer and subject, provisioning a stable
// personal root once. A changed username never changes the account ID.
func (s *Service) Account(ctx context.Context, issuer, subject, name string) (Principal, error) {
	if issuer == "" || subject == "" || name == "" {
		return Principal{}, invalidf("missing account identity")
	}
	account, err := s.store.Account(ctx, issuer, subject)
	if isNotFound(err) || (err == nil && account.Name != name) {
		err = s.store.Update(ctx, func(w Writer) error {
			var err error
			account, err = w.Account(ctx, issuer, subject)
			if isNotFound(err) {
				id := s.ids.New()
				account = domain.Account{ID: id, Issuer: issuer, Subject: subject, Name: name, Home: "homes/" + id + "/"}
				if err := w.PutAccount(ctx, account); err != nil {
					return err
				}
				return reserveSpace(ctx, w, domain.Space{Prefix: account.Home, Owner: account.ID})
			}
			if err != nil {
				return err
			}
			account.Name = name
			return w.PutAccount(ctx, account)
		})
	}
	if err != nil {
		return Principal{}, err
	}
	grants, err := s.store.Grants(ctx, account.ID)
	if err != nil {
		return Principal{}, err
	}
	return Principal{UserID: account.ID, Name: name, Home: account.Home, Prefix: account.Home, Scope: api.ScopeRW, Grants: grants}, nil
}

// AccountByName resolves the exact locally known username. The identity
// provider must confirm the current subject before sharing by name.
func (s *Service) AccountByName(ctx context.Context, name string) (string, error) {
	a, err := s.store.AccountByName(ctx, name)
	if isNotFound(err) {
		return "", notFoundf("account not found")
	}
	return a.ID, err
}

// CreateShared reserves a named administrative space.
func (s *Service) CreateShared(ctx context.Context, name string) (string, error) {
	if name == "" || strings.Contains(name, "/") {
		return "", invalidf("expected a single directory name")
	}
	prefix, err := api.CleanPrefix("shared/" + name + "/")
	if err != nil {
		return "", pathError(err)
	}
	err = s.store.Update(ctx, func(w Writer) error {
		return reserveSpace(ctx, w, domain.Space{Prefix: prefix})
	})
	if err != nil {
		return "", err
	}
	return prefix, nil
}

func reserveSpace(ctx context.Context, w Writer, space domain.Space) error {
	prefix := space.Prefix
	if err := checkConflicts(ctx, w, strings.TrimSuffix(prefix, "/"), nil); err != nil {
		return err
	}
	if _, err := w.ObjectByPath(ctx, strings.TrimSuffix(prefix, "/")); err == nil {
		return invalidf("space already occupied")
	} else if !isNotFound(err) {
		return err
	}
	entries, err := w.ListTrash(ctx, domain.TrashQuery{Prefix: prefix, Limit: 1})
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return invalidf("space contains trash")
	}
	policies, err := w.DirPolicies(ctx)
	if err != nil {
		return err
	}
	for _, policy := range policies {
		if api.IsWithin(policy.Prefix, prefix) {
			return invalidf("space contains directory policies")
		}
	}
	return w.InsertSpace(ctx, space)
}

// Grants returns the current explicit permissions for a user.
func (s *Service) Grants(ctx context.Context, userID string) ([]Grant, error) {
	return s.store.Grants(ctx, userID)
}

// SetGrant assigns or revokes access. A zero actor represents the local
// administrator command, which is limited to administrative spaces.
func (s *Service) SetGrant(ctx context.Context, actor Principal, userID, prefix string, scope api.Scope) error {
	prefix, err := api.CleanPrefix(prefix)
	if err != nil {
		return pathError(err)
	}
	if userID == "" || (scope != "" && scope != api.ScopeRW && scope != api.ScopeRO) {
		return invalidf("invalid grant")
	}
	return s.store.Update(ctx, func(w Writer) error {
		space, err := w.SpaceFor(ctx, prefix)
		if isNotFound(err) {
			return notFoundf("space not found")
		}
		if err != nil {
			return err
		}
		if actor.UserID != space.Owner || actor.KeyID != "" || (space.Owner != "" && (prefix == space.Prefix || userID == space.Owner)) {
			return newErr(ErrForbidden, nil, "only the owner can share this directory")
		}
		return w.SetGrant(ctx, userID, Grant{Prefix: prefix, Scope: scope})
	})
}

// ForPath selects the most specific grant for an account. A missing grant
// leaves the principal restricted to its own home.
func (p Principal) ForPath(path string) Principal {
	if p.UserID == "" {
		return p
	}
	p.Prefix, p.Scope = p.Home, api.ScopeRW
	if api.IsWithin(path, p.Home) {
		return p
	}
	for _, grant := range p.Grants {
		if api.IsWithin(path, grant.Prefix) && (p.Prefix == p.Home || len(grant.Prefix) > len(p.Prefix)) {
			p.Prefix, p.Scope = grant.Prefix, grant.Scope
		}
	}
	return p
}

// checkWrite refreshes grants under the writer lock. The grant used to open
// a folder must not authorize writes into a nested read-only subtree.
func checkWrite(ctx context.Context, w Writer, p Principal, path string) error {
	if p.UserID == "" {
		return p.checkPath(path)
	}
	grants, err := w.Grants(ctx, p.UserID)
	if err != nil {
		return err
	}
	p.Grants = grants
	p = p.ForPath(path)
	if err := p.require(api.ScopeRW); err != nil {
		return err
	}
	return p.checkPath(path)
}

func spaceAt(ctx context.Context, r Reader, path string) (domain.Space, error) {
	space, err := r.SpaceFor(ctx, path)
	if isNotFound(err) {
		return domain.Space{}, nil
	}
	return space, err
}

// protectObject is shared by API and browser mutations. A transfer across
// spaces cannot implicitly publish content in the receiving space.
func protectObject(ctx context.Context, w Writer, p Principal, o *domain.Object, source string) error {
	if err := checkWrite(ctx, w, p, o.Path); err != nil {
		return err
	}
	dest, err := spaceAt(ctx, w, o.Path)
	if err != nil {
		return err
	}
	if dest.Owner != "" {
		o.Visibility = api.Private
	}
	if source != "" {
		origin, err := spaceAt(ctx, w, source)
		if err != nil {
			return err
		}
		if origin.Prefix != dest.Prefix {
			o.Visibility = api.Private
		}
	}
	return nil
}

func personalObject(ctx context.Context, r Reader, o domain.Object) (bool, error) {
	space, err := spaceAt(ctx, r, o.Path)
	if err != nil || space.Owner != "" || !o.IsSymlink() || !o.Target.Live() {
		return space.Owner != "", err
	}
	space, err = spaceAt(ctx, r, o.Target.Path)
	return space.Owner != "", err
}
