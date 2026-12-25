CREATE TABLE accounts (
    id TEXT PRIMARY KEY,
    issuer TEXT NOT NULL,
    subject TEXT NOT NULL,
    username TEXT NOT NULL,
    UNIQUE (issuer, subject)
) STRICT;
CREATE INDEX accounts_username ON accounts (username);

CREATE TABLE spaces (
    prefix TEXT PRIMARY KEY,
    owner TEXT REFERENCES accounts(id),
    UNIQUE (owner)
) STRICT;

CREATE TABLE grants (
    account_id TEXT NOT NULL REFERENCES accounts(id),
    prefix TEXT NOT NULL,
    scope TEXT NOT NULL CHECK (scope IN ('ro', 'rw')),
    PRIMARY KEY (account_id, prefix)
) STRICT;
CREATE INDEX grants_prefix ON grants (prefix);
