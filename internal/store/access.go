package store

import (
	"context"
	"fmt"

	"go.xchunk.org/vela/internal/domain"
)

const accountSelect = `SELECT a.id, a.issuer, a.subject, a.username, s.prefix
	FROM accounts a JOIN spaces s ON s.owner = a.id`

func scanAccount(row scanner) (domain.Account, error) {
	var a domain.Account
	err := row.Scan(&a.ID, &a.Issuer, &a.Subject, &a.Name, &a.Home)
	if err != nil {
		return domain.Account{}, fmt.Errorf("read account: %w", mapErr(err))
	}
	return a, nil
}

// Account resolves a stable identity.
func (q reads) Account(ctx context.Context, issuer, subject string) (domain.Account, error) {
	return scanAccount(q.db.QueryRowContext(ctx, accountSelect+` WHERE a.issuer = ? AND a.subject = ?`, issuer, subject))
}

// AccountByName rejects ambiguous matches after a login name is reused.
func (q reads) AccountByName(ctx context.Context, name string) (domain.Account, error) {
	return scanAccount(q.db.QueryRowContext(ctx, accountSelect+` WHERE a.username = ? AND
		(SELECT count(*) FROM accounts WHERE username = ?) = 1`, name, name))
}

// PutAccount updates a display name without rebinding a subject.
func (t *Tx) PutAccount(ctx context.Context, a domain.Account) error {
	_, err := t.tx.ExecContext(ctx, `INSERT INTO accounts (id, issuer, subject, username) VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET username = excluded.username`, a.ID, a.Issuer, a.Subject, a.Name)
	if err != nil {
		return fmt.Errorf("write account: %w", mapErr(err))
	}
	return nil
}

// InsertSpace reserves a root.
func (t *Tx) InsertSpace(ctx context.Context, space domain.Space) error {
	_, err := t.tx.ExecContext(ctx, `INSERT INTO spaces (prefix, owner) VALUES (?, nullif(?, ''))`, space.Prefix, space.Owner)
	if err != nil {
		return fmt.Errorf("reserve space: %w", mapErr(err))
	}
	return nil
}

// SpaceFor resolves the space containing path.
func (q reads) SpaceFor(ctx context.Context, path string) (domain.Space, error) {
	var space domain.Space
	err := q.db.QueryRowContext(ctx, `SELECT prefix, coalesce(owner, '') FROM spaces
		WHERE substr(?, 1, length(prefix)) = prefix`, path).Scan(&space.Prefix, &space.Owner)
	if err != nil {
		return domain.Space{}, fmt.Errorf("read space: %w", mapErr(err))
	}
	return space, nil
}

// Grants lists an account's explicit permissions.
func (q reads) Grants(ctx context.Context, id string) ([]domain.Grant, error) {
	rows, err := q.db.QueryContext(ctx, `SELECT prefix, scope FROM grants WHERE account_id = ? ORDER BY prefix`, id)
	if err != nil {
		return nil, fmt.Errorf("list grants: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var grants []domain.Grant
	for rows.Next() {
		var grant domain.Grant
		if err := rows.Scan(&grant.Prefix, &grant.Scope); err != nil {
			return nil, fmt.Errorf("read grant: %w", err)
		}
		grants = append(grants, grant)
	}
	return grants, rows.Err()
}

// SetGrant assigns or removes a permission.
func (t *Tx) SetGrant(ctx context.Context, id string, grant domain.Grant) error {
	var err error
	if grant.Scope == "" {
		_, err = t.tx.ExecContext(ctx, `DELETE FROM grants WHERE account_id = ? AND prefix = ?`, id, grant.Prefix)
	} else {
		_, err = t.tx.ExecContext(ctx, `INSERT INTO grants (account_id, prefix, scope) VALUES (?, ?, ?)
			ON CONFLICT(account_id, prefix) DO UPDATE SET scope = excluded.scope`, id, grant.Prefix, grant.Scope)
	}
	if err != nil {
		return fmt.Errorf("write grant: %w", mapErr(err))
	}
	return nil
}

// MoveGrants relocates permissions with their directory.
func (t *Tx) MoveGrants(ctx context.Context, from, to string) error {
	_, err := t.tx.ExecContext(ctx, `UPDATE grants SET prefix = ? || substr(prefix, length(?) + 1)
		WHERE prefix >= ? AND prefix < ?`, to, from, from, prefixUpper(from))
	if err != nil {
		return fmt.Errorf("move grants: %w", mapErr(err))
	}
	return nil
}
