package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"go.xchunk.org/vela/internal/domain"
)

func (q reads) listSpaces(ctx context.Context, condition string, args ...any) ([]domain.Space, error) {
	rows, err := q.db.QueryContext(ctx, "SELECT "+spaceCols+" FROM spaces "+condition+" ORDER BY prefix", args...)
	if err != nil {
		return nil, fmt.Errorf("query spaces: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var spaces []domain.Space
	for rows.Next() {
		space, err := scanSpace(rows)
		if err != nil {
			return nil, err
		}
		spaces = append(spaces, space)
	}
	return spaces, rows.Err()
}

// Spaces lists all reserved prefixes.
func (q reads) Spaces(ctx context.Context) ([]domain.Space, error) {
	return q.listSpaces(ctx, "")
}

// SpacesOverlapping includes ancestors and descendants without scanning unrelated homes.
func (q reads) SpacesOverlapping(ctx context.Context, prefix string) ([]domain.Space, error) {
	if prefix == "" {
		return q.Spaces(ctx)
	}
	condition := "WHERE (prefix >= ? AND prefix < ?)"
	args := []any{prefix, prefixUpper(prefix)}
	for i := 0; i < len(prefix)-1; i++ {
		if prefix[i] == '/' {
			condition += " OR prefix = ?"
			args = append(args, prefix[:i+1])
		}
	}
	return q.listSpaces(ctx, condition, args...)
}

// HomesPrefix returns the claimed root or an empty string before provisioning.
func (q reads) HomesPrefix(ctx context.Context) (string, error) {
	var prefix string
	err := q.db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = 'homes_prefix'").Scan(&prefix)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read homes prefix: %w", err)
	}
	return prefix, nil
}

const accountCols = "id, issuer, subject, name, created_at, updated_at"

func scanAccount(sc scanner) (domain.Account, error) {
	var v domain.Account
	var createdAt int64
	var updatedAt int64
	if err := sc.Scan(&v.ID, &v.Issuer, &v.Subject, &v.Name, &createdAt, &updatedAt); err != nil {
		return domain.Account{}, mapErr(err)
	}
	v.CreatedAt = fromMS(createdAt)
	v.UpdatedAt = fromMS(updatedAt)
	return v, nil
}

// AccountByIdentity retrieves a single matching row.
func (q reads) AccountByIdentity(ctx context.Context, issuer, subject string) (domain.Account, error) {
	return scanAccount(q.db.QueryRowContext(ctx, "SELECT "+accountCols+" FROM accounts WHERE issuer = ? AND subject = ?", issuer, subject))
}

// AccountByID retrieves a single matching row.
func (q reads) AccountByID(ctx context.Context, id string) (domain.Account, error) {
	return scanAccount(q.db.QueryRowContext(ctx, "SELECT "+accountCols+" FROM accounts WHERE id = ?", id))
}

// InsertAccount persists a new row.
func (t *Tx) InsertAccount(ctx context.Context, a domain.Account) error {
	_, err := t.tx.ExecContext(ctx, "INSERT INTO accounts ("+accountCols+") VALUES (?,?,?,?,?,?)", a.ID, a.Issuer, a.Subject, a.Name, ms(a.CreatedAt), ms(a.UpdatedAt))
	if err != nil {
		return fmt.Errorf("insert accounts: %w", mapErr(err))
	}
	return nil
}

const spaceCols = "prefix, kind, account_id, created_at"

func scanSpace(sc scanner) (domain.Space, error) {
	var v domain.Space
	var accountID sql.NullString
	var createdAt int64
	if err := sc.Scan(&v.Prefix, &v.Kind, &accountID, &createdAt); err != nil {
		return domain.Space{}, mapErr(err)
	}
	v.AccountID = accountID.String
	v.CreatedAt = fromMS(createdAt)
	return v, nil
}

// SpaceByAccount retrieves a single matching row.
func (q reads) SpaceByAccount(ctx context.Context, id string) (domain.Space, error) {
	return scanSpace(q.db.QueryRowContext(ctx, "SELECT "+spaceCols+" FROM spaces WHERE account_id = ?", id))
}

// InsertSpace persists a new row.
func (t *Tx) InsertSpace(ctx context.Context, space domain.Space) error {
	_, err := t.tx.ExecContext(ctx, "INSERT INTO spaces ("+spaceCols+") VALUES (?,?,NULLIF(?, ''),?)", space.Prefix, space.Kind, space.AccountID, ms(space.CreatedAt))
	if err != nil {
		return fmt.Errorf("insert spaces: %w", mapErr(err))
	}
	return nil
}

const accountSessionCols = "id_hash, account_id, access_token, created_at, last_seen_at, expires_at"

func scanAccountSession(sc scanner) (domain.AccountSession, error) {
	var v domain.AccountSession
	var createdAt int64
	var lastSeenAt int64
	var expiresAt int64
	if err := sc.Scan(&v.IDHash, &v.AccountID, &v.AccessToken, &createdAt, &lastSeenAt, &expiresAt); err != nil {
		return domain.AccountSession{}, mapErr(err)
	}
	v.CreatedAt = fromMS(createdAt)
	v.LastSeenAt = fromMS(lastSeenAt)
	v.ExpiresAt = fromMS(expiresAt)
	return v, nil
}

// AccountSessionByHash retrieves a single matching row.
func (q reads) AccountSessionByHash(ctx context.Context, hash []byte) (domain.AccountSession, error) {
	return scanAccountSession(q.db.QueryRowContext(ctx, "SELECT "+accountSessionCols+" FROM account_sessions WHERE id_hash = ?", hash))
}

// InsertAccountSession persists a new row.
func (t *Tx) InsertAccountSession(ctx context.Context, session domain.AccountSession) error {
	_, err := t.tx.ExecContext(ctx, "INSERT INTO account_sessions ("+accountSessionCols+") VALUES (?,?,?,?,?,?)", session.IDHash, session.AccountID, session.AccessToken, ms(session.CreatedAt), ms(session.LastSeenAt), ms(session.ExpiresAt))
	if err != nil {
		return fmt.Errorf("insert account_sessions: %w", mapErr(err))
	}
	return nil
}

const savedDirectoryCols = "id, prefix, creator_account_id"

func scanSavedDirectory(sc scanner) (domain.SavedDirectory, error) {
	var v domain.SavedDirectory
	var accountID sql.NullString
	if err := sc.Scan(&v.ID, &v.Prefix, &accountID); err != nil {
		return domain.SavedDirectory{}, mapErr(err)
	}
	v.CreatorAccountID = accountID.String
	return v, nil
}

// SavedDirectoryByPrefix retrieves a single matching row.
func (q reads) SavedDirectoryByPrefix(ctx context.Context, prefix string) (domain.SavedDirectory, error) {
	return scanSavedDirectory(q.db.QueryRowContext(ctx, "SELECT "+savedDirectoryCols+" FROM saved_directories WHERE prefix = ?", prefix))
}

// InsertSavedDirectory persists a new row.
func (t *Tx) InsertSavedDirectory(ctx context.Context, dir domain.SavedDirectory) error {
	_, err := t.tx.ExecContext(ctx, "INSERT INTO saved_directories ("+savedDirectoryCols+") VALUES (?,?,NULLIF(?, ''))", dir.ID, dir.Prefix, dir.CreatorAccountID)
	if err != nil {
		return fmt.Errorf("insert saved_directories: %w", mapErr(err))
	}
	return nil
}

// SavedDirectoriesWithin lists matching directories in prefix order.
func (q reads) SavedDirectoriesWithin(ctx context.Context, prefix string) ([]domain.SavedDirectory, error) {
	var condition string
	var args []any
	if prefix != "" {
		condition = "WHERE prefix >= ? AND prefix < ?"
		args = []any{prefix, prefixUpper(prefix)}
	}
	rows, err := q.db.QueryContext(ctx, "SELECT "+savedDirectoryCols+" FROM saved_directories "+condition+" ORDER BY prefix, id", args...)
	if err != nil {
		return nil, fmt.Errorf("query saved_directories: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var result []domain.SavedDirectory
	for rows.Next() {
		v, err := scanSavedDirectory(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}

const directoryTrashEntryCols = "id, original_prefix, creator_account_id, deleted_at, deleted_by_key, group_id, group_base, group_kind"

func scanDirectoryTrashEntry(sc scanner) (domain.DirectoryTrashEntry, error) {
	var v domain.DirectoryTrashEntry
	var accountID sql.NullString
	var deletedAt int64
	if err := sc.Scan(&v.ID, &v.OriginalPrefix, &accountID, &deletedAt, &v.DeletedBy, &v.GroupID, &v.GroupBase, &v.GroupKind); err != nil {
		return domain.DirectoryTrashEntry{}, mapErr(err)
	}
	v.CreatorAccountID = accountID.String
	v.DeletedAt = fromMS(deletedAt)
	return v, nil
}

// InsertDirectoryTrash persists a new row.
func (t *Tx) InsertDirectoryTrash(ctx context.Context, entry domain.DirectoryTrashEntry) error {
	_, err := t.tx.ExecContext(ctx, "INSERT INTO directory_trash ("+directoryTrashEntryCols+") VALUES (?,?,NULLIF(?, ''),?,?,?,?,?)", entry.ID, entry.OriginalPrefix, entry.CreatorAccountID, ms(entry.DeletedAt), entry.DeletedBy, entry.GroupID, entry.GroupBase, entry.GroupKind)
	if err != nil {
		return fmt.Errorf("insert directory_trash: %w", mapErr(err))
	}
	return nil
}

// DirectoryTrashGroup lists matching directories in prefix order.
func (q reads) DirectoryTrashGroup(ctx context.Context, id string) ([]domain.DirectoryTrashEntry, error) {
	condition := "WHERE group_id = ?"
	args := []any{id}
	rows, err := q.db.QueryContext(ctx, "SELECT "+directoryTrashEntryCols+" FROM directory_trash "+condition+" ORDER BY original_prefix, id", args...)
	if err != nil {
		return nil, fmt.Errorf("query directory_trash: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var result []domain.DirectoryTrashEntry
	for rows.Next() {
		v, err := scanDirectoryTrashEntry(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}

// DirectoryTrashWithin lists matching directories in prefix order.
func (q reads) DirectoryTrashWithin(ctx context.Context, prefix string) ([]domain.DirectoryTrashEntry, error) {
	var condition string
	var args []any
	if prefix != "" {
		condition = "WHERE original_prefix >= ? AND original_prefix < ?"
		args = []any{prefix, prefixUpper(prefix)}
	}
	rows, err := q.db.QueryContext(ctx, "SELECT "+directoryTrashEntryCols+" FROM directory_trash "+condition+" ORDER BY original_prefix, id", args...)
	if err != nil {
		return nil, fmt.Errorf("query directory_trash: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var result []domain.DirectoryTrashEntry
	for rows.Next() {
		v, err := scanDirectoryTrashEntry(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}

// SetHomesPrefix claims an unused root once.
func (t *Tx) SetHomesPrefix(ctx context.Context, prefix string) error {
	_, err := t.tx.ExecContext(ctx, "INSERT INTO meta (key, value) VALUES ('homes_prefix', ?)", prefix)
	if err != nil {
		return fmt.Errorf("SetHomesPrefix: %w", mapErr(err))
	}
	return nil
}

// UpdateAccountName records the latest display name.
func (t *Tx) UpdateAccountName(ctx context.Context, id, name string, at time.Time) error {
	_, err := t.tx.ExecContext(ctx, "UPDATE accounts SET name = ?, updated_at = ? WHERE id = ?", name, ms(at), id)
	if err != nil {
		return fmt.Errorf("UpdateAccountName: %w", mapErr(err))
	}
	return nil
}

// TouchAccountSession advances activity without letting slower requests move it backward.
func (t *Tx) TouchAccountSession(ctx context.Context, hash []byte, at time.Time) error {
	_, err := t.tx.ExecContext(ctx, "UPDATE account_sessions SET last_seen_at = ? WHERE id_hash = ? AND last_seen_at < ?", ms(at), hash, ms(at))
	if err != nil {
		return fmt.Errorf("TouchAccountSession: %w", mapErr(err))
	}
	return nil
}

// DeleteAccountSession ends one browser session.
func (t *Tx) DeleteAccountSession(ctx context.Context, hash []byte) error {
	_, err := t.tx.ExecContext(ctx, "DELETE FROM account_sessions WHERE id_hash = ?", hash)
	if err != nil {
		return fmt.Errorf("DeleteAccountSession: %w", mapErr(err))
	}
	return nil
}

// DeleteAccountSessions ends all sessions for one account.
func (t *Tx) DeleteAccountSessions(ctx context.Context, accountID string) (int, error) {
	res, err := t.tx.ExecContext(ctx, "DELETE FROM account_sessions WHERE account_id = ?", accountID)
	if err != nil {
		return 0, fmt.Errorf("DeleteAccountSessions: %w", mapErr(err))
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// DeleteStaleAccountSessions removes expired and idle sessions.
func (t *Tx) DeleteStaleAccountSessions(ctx context.Context, now, idleCutoff time.Time) (int, error) {
	res, err := t.tx.ExecContext(ctx, "DELETE FROM account_sessions WHERE expires_at <= ? OR last_seen_at < ?", ms(now), ms(idleCutoff))
	if err != nil {
		return 0, fmt.Errorf("DeleteStaleAccountSessions: %w", mapErr(err))
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// UpdateSavedDirectoryPrefix moves a directory without changing its creator.
func (t *Tx) UpdateSavedDirectoryPrefix(ctx context.Context, id, prefix string) error {
	_, err := t.tx.ExecContext(ctx, "UPDATE saved_directories SET prefix = ? WHERE id = ?", prefix, id)
	if err != nil {
		return fmt.Errorf("UpdateSavedDirectoryPrefix: %w", mapErr(err))
	}
	return nil
}

// DeleteSavedDirectory removes one live directory.
func (t *Tx) DeleteSavedDirectory(ctx context.Context, id string) error {
	_, err := t.tx.ExecContext(ctx, "DELETE FROM saved_directories WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("DeleteSavedDirectory: %w", mapErr(err))
	}
	return nil
}

// DeleteDirectoryTrash removes one directory from trash.
func (t *Tx) DeleteDirectoryTrash(ctx context.Context, id string) error {
	_, err := t.tx.ExecContext(ctx, "DELETE FROM directory_trash WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("DeleteDirectoryTrash: %w", mapErr(err))
	}
	return nil
}
