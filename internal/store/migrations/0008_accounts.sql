CREATE TABLE accounts (
    id         TEXT    PRIMARY KEY,
    issuer     TEXT    NOT NULL,
    subject    TEXT    NOT NULL,
    name       TEXT    NOT NULL, -- last seen username; for display, never for lookup
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (issuer, subject)
) STRICT;

CREATE TABLE spaces (
    prefix     TEXT    PRIMARY KEY CHECK (prefix <> '' AND substr(prefix, -1) = '/'),
    kind       TEXT    NOT NULL CHECK (kind IN ('personal', 'shared')),
    account_id TEXT    UNIQUE REFERENCES accounts (id),
    created_at INTEGER NOT NULL,
    CHECK ((kind = 'personal') = (account_id IS NOT NULL))
) STRICT;

CREATE TABLE account_sessions (
    id_hash      BLOB    PRIMARY KEY,
    account_id   TEXT    NOT NULL REFERENCES accounts (id),
    access_token TEXT    NOT NULL,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL
) STRICT;
CREATE INDEX account_sessions_account ON account_sessions (account_id);

CREATE TABLE saved_directories (
    id                 TEXT PRIMARY KEY,
    prefix             TEXT NOT NULL UNIQUE CHECK (prefix <> '' AND substr(prefix, -1) = '/'),
    creator_account_id TEXT REFERENCES accounts (id)
) STRICT;

CREATE TABLE directory_trash (
    id                 TEXT PRIMARY KEY,
    original_prefix    TEXT NOT NULL CHECK (original_prefix <> '' AND substr(original_prefix, -1) = '/'),
    creator_account_id TEXT REFERENCES accounts (id),
    deleted_at         INTEGER NOT NULL,
    deleted_by_key     TEXT NOT NULL,
    group_id           TEXT NOT NULL CHECK (group_id <> ''),
    group_base         TEXT NOT NULL,
    group_kind         TEXT NOT NULL
) STRICT;
CREATE INDEX directory_trash_group ON directory_trash (group_id);
