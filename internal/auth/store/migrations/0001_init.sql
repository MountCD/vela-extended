CREATE TABLE users (
    id                   TEXT    PRIMARY KEY,
    username             TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    password_hash        TEXT    NOT NULL, -- PHC string, section 4
    disabled             INTEGER NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1)),
    temporary_expires_at INTEGER,          -- set while the password is temporary
    created_at           INTEGER NOT NULL,
    updated_at           INTEGER NOT NULL,
    last_login_at        INTEGER,
    generation           INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE TABLE sessions (
    id           TEXT    PRIMARY KEY,      -- public ID for listing and revoking
    token_hash   BLOB    NOT NULL UNIQUE,  -- SHA-256 of the cookie value
    user_id      TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind         TEXT    NOT NULL CHECK (kind IN ('setup', 'full')),
    amr          TEXT    NOT NULL,         -- 'pwd' or 'hwk'
    user_agent   TEXT    NOT NULL DEFAULT '',
    auth_time    INTEGER NOT NULL,         -- last proof of identity
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL
) STRICT;
CREATE INDEX sessions_user ON sessions (user_id);

CREATE TABLE auth_requests (
    id              TEXT    PRIMARY KEY,
    binding_hash    BLOB    NOT NULL,      -- section 7
    client_id       TEXT    NOT NULL,
    redirect_uri    TEXT    NOT NULL,
    scopes          TEXT    NOT NULL,
    state           TEXT    NOT NULL,
    nonce           TEXT    NOT NULL,
    code_challenge  TEXT    NOT NULL,
    force_login     INTEGER NOT NULL DEFAULT 0 CHECK (force_login IN (0, 1)),
    session_id      TEXT    REFERENCES sessions (id) ON DELETE CASCADE,
    code_hash       BLOB    UNIQUE,
    code_expires_at INTEGER,
    code_used_at    INTEGER,
    created_at      INTEGER NOT NULL,
    expires_at      INTEGER NOT NULL
) STRICT;

CREATE TABLE access_tokens (
    id              TEXT    PRIMARY KEY,
    session_id      TEXT    NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
    auth_request_id TEXT    NOT NULL,      -- not a foreign key: requests are purged earlier
    created_at      INTEGER NOT NULL,
    expires_at      INTEGER NOT NULL
) STRICT;
CREATE INDEX access_tokens_session ON access_tokens (session_id);

CREATE TABLE signing_keys (
    id         TEXT    PRIMARY KEY,
    pkcs8      BLOB    NOT NULL,
    created_at INTEGER NOT NULL,
    retired_at INTEGER
) STRICT;

CREATE TABLE settings (name TEXT PRIMARY KEY, value BLOB NOT NULL) STRICT;
