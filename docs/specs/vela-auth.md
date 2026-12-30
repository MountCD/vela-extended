# Vela Auth

Status: accepted, not fully implemented. Part A (the server) is implemented by
[plan 03](../plans/03-vela-auth-server.md), part B (`velad` as its client) by
[plan 04](../plans/04-accounts-and-personal-spaces.md). Short name in plans:
**AUTH**.

`vela-auth` is a separate process that owns accounts, passwords, sign-in sessions
and OpenID Connect. `velad` owns files and access to them
([user-access.md](user-access.md), ACC). They share no database. Passkeys are
specified in [passkeys.md](passkeys.md).

MUST, SHOULD and MAY have their usual meaning. Texts in quotation marks are part
of the contract.

---

# Part A: the server

## 1. Shape

One client (`velad`), one issuer, no registration, no administration over HTTP.

```mermaid
flowchart LR
    B[Browser] -->|files| V[velad]
    B -->|sign in, account| A[vela-auth]
    V -->|token, userinfo, revoke, lookup| A
    C[velad user] -->|Unix socket| A
    A --> U[(auth.sqlite)]
    V --> D[(vela.db)]
```

### 1.1 Packages

| Package | Holds | May import |
| --- | --- | --- |
| `cmd/vela-auth` | `main` only | `internal/auth/authcmd` |
| `internal/auth/authcmd` | cobra commands, wiring, listeners, shutdown, cleanup loop | everything below |
| `internal/auth/config` | environment and flags | `api` (durations) |
| `internal/auth/store` | SQLite, migrations, queries | `internal/auth/model` |
| `internal/auth/model` | plain types and sentinel errors | standard library |
| `internal/auth/account` | passwords, sign-in, activation, sessions, throttling | `model`, store through an interface declared here |
| `internal/auth/provider` | the only importer of `github.com/zitadel/oidc` | `model`, `account` |
| `internal/auth/web` | pages, forms, cookies, headers | `account`, `internal/index` (assets and icons only) |
| `internal/auth/adminsock` | the socket's handler | `account` |
| `internal/auth/adminclient` | the client and DTOs used by `velad user` | standard library |

`internal/archtest` MUST enforce: `cmd/vela` and `cmd/velad` never link
`github.com/zitadel/`, `github.com/go-webauthn/` or `internal/auth/store`; `cmd/vela`
never links `github.com/coreos/go-oidc`; `internal/auth` never imports
`internal/service`, `internal/store`, `internal/server` or `internal/wire`.

### 1.2 Configuration

Same precedence rules as `velad`: flag, environment, default.

| Variable | Default | Meaning |
| --- | --- | --- |
| `VELA_AUTH_LISTEN` | `:9090` | listen address |
| `VELA_AUTH_ISSUER` | required | public origin, for example `https://auth.example.com` |
| `VELA_AUTH_CLIENT_URL` | required | public origin of `velad`, for example `https://store.example.com` |
| `VELA_AUTH_CLIENT_ID` | `vela` | OIDC client ID |
| `VELA_AUTH_CLIENT_SECRET_FILE` | required | file with the client secret, at least 32 characters after trimming |
| `VELA_AUTH_DB` | `/data/auth.sqlite` | database file |
| `VELA_AUTH_SOCKET` | `/socket/admin.sock` | administration socket |
| `VELA_AUTH_TRUSTED_PROXIES` | loopback | as `VELA_TRUSTED_PROXIES` |
| `VELA_AUTH_SESSION_IDLE` | `7d` | idle timeout of a sign-in session |
| `VELA_AUTH_SESSION_MAX` | `30d` | absolute lifetime |
| `VELA_AUTH_INSECURE` | `off` | plain HTTP for local development |
| `VELA_AUTH_SITE_TITLE` | `Vela` | name on the pages |
| `VELA_AUTH_LOG_LEVEL`, `VELA_AUTH_LOG_FORMAT` | `info`, `json` | as in `velad` |

Validation at startup, all errors reported together:

- Issuer and client URL are bare origins: scheme and host, no path, query,
  fragment, credentials or trailing slash, and they have different hosts.
- Both use `https`, unless `VELA_AUTH_INSECURE=on`; then both must use `http` and
  a loopback host: `localhost`, any `*.localhost`, or a loopback address.
- The redirect URI is not configurable: `<client URL>/_vela/auth/callback`.

Commands: `serve` (default), `backup --out FILE` (`VACUUM INTO`, file mode 0600,
target must not exist), `healthcheck`, `version`.

## 2. Database

WAL, `foreign_keys=1`, `busy_timeout=5000`, **`synchronous=FULL`**: a revocation
must survive a power loss. One connection, `BEGIN IMMEDIATE`. File 0600 in a
0700 directory. Migrations are embedded files `NNNN_name.sql` applied like those
of `internal/store`. The schema on the unfinished branch was never released:
replace it, do not migrate it.

```sql
-- 0001_init.sql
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
    code_replayed_at INTEGER,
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
CREATE INDEX access_tokens_auth_request ON access_tokens (auth_request_id);

CREATE TABLE signing_keys (
    id         TEXT    PRIMARY KEY,
    pkcs8      BLOB    NOT NULL,
    created_at INTEGER NOT NULL,
    retired_at INTEGER
) STRICT;

CREATE TABLE settings (name TEXT PRIMARY KEY, value BLOB NOT NULL) STRICT;
```

`ON DELETE CASCADE` from sessions is the core of revocation: deleting a session
kills its access tokens and unfinished sign-ins in the same statement. No code
path may invalidate a session in any other way.

A cleanup runs at startup and hourly: expired sessions, idle sessions, tokens
past expiry, and auth requests one hour past expiry.

## 3. Accounts

ID: lower-case ULID, never changes, is the OIDC `sub`. Username:
`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`, unique ignoring case, shown as entered.

| Status | Condition | Can |
| --- | --- | --- |
| `disabled` | `disabled=1` | nothing |
| `pending` | `temporary_expires_at` set | sign in and finish setup before the temporary password expires |
| `active` | otherwise | sign in |

Every operation below is one transaction and increments `generation` unless noted:

| Operation | Effect |
| --- | --- |
| create | new pending account with a temporary password valid for 24 hours |
| reset password | new temporary password, status pending, delete all sessions and passkeys |
| disable, enable | set the flag, delete all sessions |
| revoke sessions | delete all sessions |
| finish setup | permanent password, optional new username, delete all sessions, create a full one |
| change password | new hash, delete all **other** sessions |
| change username | update the name; sessions stay, `generation` unchanged |

Temporary password: 32 random bytes, base64url. Shown once by the command that
created it; only its hash is stored. After expiration an administrator must
reset the password before the user can sign in or finish setup.

`generation` closes a race: verifying a password takes long and happens outside
the transaction. The transaction that creates the session requires the
generation that was read with the hash, `disabled=0` and an unexpired temporary
password. Zero rows updated means invalid credentials.

## 4. Passwords

- Argon2id, version 19, time 3, memory 65536 KiB, parallelism 4, 16-byte random
  salt, 32-byte output, stored as a PHC string
  `$argon2id$v=19$m=65536,t=3,p=4$SALT$HASH` (unpadded standard base64).
  Verification uses the parameters of the stored string. After a successful
  sign-in with other parameters, store a new hash. Accept stored version 19
  profiles with memory 32768–65536 KiB, time 2–3, parallelism 1–4, 16-byte
  salts and 32-byte outputs.
- At most 4 hashes are computed at once per process (a semaphore that respects
  the request context). Each one takes 64 MiB, so an unlimited number would let
  anonymous visitors exhaust memory.
- Before hashing: must be valid UTF-8 and at most 1024 bytes, then NFKC.
- A new permanent password has at least 15 characters (code points after NFKC),
  contains at least 5 different ones, does not equal the username ignoring case,
  and differs from the current or temporary password. No composition rules, no
  forced rotation, pasting allowed.
- An unknown username is checked against a fixed dummy hash with the same
  parameters, so it costs the same time.

Messages: "Use at least 15 characters.", "This password is too simple.", "Choose a
different password.", "The passwords do not match."

## 5. Throttling

Two token buckets in memory, both consumed only by failures, both checked before
hashing:

| Key | Burst | Refill |
| --- | --- | --- |
| client IP (IPv6: its /64) | 10 | 10 per minute |
| lower-cased username, existing or not | 10 | 1 per minute |

- They guard every place where a password is checked, including re-entry on the
  account pages, and passkey sign-in (IP bucket only).
- Blocked: `429`, `Retry-After`, "Too many failed attempts. Try again later." The
  text is the same for both buckets.
- Each map holds at most 10000 entries; full buckets are swept every minute, and
  when the limit is reached the fullest entries go first.
- Accepted consequence: somebody who knows a username can slow down password
  sign-in for it. Existing sessions and passkeys are not affected.

## 6. Sessions and cookies

| Cookie | Content | Lifetime |
| --- | --- | --- |
| `__Host-vela_auth` | session token, 32 random bytes, base64url | until the session's `expires_at` |
| `__Host-vela_auth_flow` | browser binding, 32 random bytes, base64url | browser session |

Both: `Path=/`, `Secure`, `HttpOnly`, `SameSite=Lax`, no `Domain`. With
`VELA_AUTH_INSECURE=on` they are named `vela_auth` and `vela_auth_flow` and have
no `Secure`.

- `Lax`, not `Strict`: the browser arrives at `/authorize` from another site.
- The session token is new after every sign-in, setup and password change.
- A `setup` session lives 10 minutes, or until the temporary password expires if
  that is sooner. It opens `/setup` and nothing else; in particular it never
  completes an authorization request.
- A `full` session is valid while `now < expires_at`, `now - last_seen_at <=
  idle`, and its user is active. `last_seen_at` is written at most once per hour.

## 7. Authorization flow

```mermaid
sequenceDiagram
    participant B as Browser
    participant V as velad
    participant A as vela-auth
    B->>V: GET /_vela/auth/login?next=/x/
    V-->>B: 303 /authorize (state, nonce, S256 challenge) + state cookie
    B->>A: GET /authorize
    A-->>B: 302 /login?request=ID + binding cookie
    B->>A: POST /login
    A-->>B: 303 /authorize/callback?id=ID + session cookie
    B->>A: GET /authorize/callback?id=ID
    A-->>B: 302 velad callback (code, state, iss)
    B->>V: GET /_vela/auth/callback
    V->>A: POST /token (code, verifier, client secret)
    A-->>V: ID token, access token
    V->>A: GET /userinfo
    V-->>B: 303 /x/ + velad session cookie
```

### 7.1 Browser binding (critical)

The library answers `/authorize/callback?id=ID` for **whoever** knows the ID of a
completed request. Without more, this attack works: the attacker starts a sign-in
in their own browser, sends the victim the link `/login?request=ID`, the victim
signs in, and the attacker opens the callback and is signed in as the victim.

Therefore every authorization request is bound to the browser that started it:

1. The handler in front of `/authorize` reads `__Host-vela_auth_flow`. If it is
   missing or not 43 base64url characters, generate a new value and set it.
2. It passes the value to the storage through the request context.
   `CreateAuthRequest` stores its SHA-256 in `binding_hash` and fails if the
   context has none.
3. `GET /login`, `POST /login`, `GET /setup`, `POST /setup` and
   `/authorize/callback` load the request by ID and require
   `subtle.ConstantTimeCompare(SHA-256(cookie), binding_hash) == 1`.
4. A mismatch, an unknown, expired or already used request all give the same page:
   `400`, "This sign-in has expired", "Start again from Vela.", with the link
   "Continue to Vela" to `<client URL>/_vela/auth/login`.

The value may be shared by several tabs and is not replaced while it exists.
Browser form POSTs check the origin before reading the bounded body. At the
CSRF step, a request ID without a valid binding cookie receives the same
expired-request page. An origin or CSRF rejection otherwise returns 403.

### 7.2 Rules for `/authorize`

`GET` only. Checked by the library: client, exact redirect URI, response type.
Checked by us in `CreateAuthRequest`, because the library does not insist:

- `code_challenge` present and `code_challenge_method` exactly `S256`; the library
  treats an empty method as `plain` and a missing challenge as acceptable;
- `state` and `nonce` present, each at most 512 bytes;
- `response_mode` empty or `query`;
- `prompt=none` fails with `login_required`; `prompt=login` or `max_age=0` sets
  `force_login`.

An auth request lives 30 minutes.

### 7.3 Sign-in page

`GET /login?request=ID`: if the browser has a valid full session and
`force_login=0`, complete the request at once. Otherwise show the form.
`POST /login` verifies the password. Then:

| Account | Next |
| --- | --- |
| pending | setup session, `303 /setup?request=ID` |
| active | full session, complete the request, `303 /authorize/callback?id=ID` |

Completing a request is one statement: set `session_id` where `session_id IS
NULL` and the request has not expired. If it expires or is completed by another
submission while credentials are being processed, keep the newly issued local
session and show the expired-request page. Without `request`, sign-in and setup
end at `303 /account`. All failures read "The username or password is incorrect.",
including disabled accounts and expired temporary passwords, with status `401`.

### 7.4 Setup page

Requires a setup session; without one, `303 /login` with the same `request`.
Fields: "Username" (prefilled, may be changed), "New password", "Confirm
password", button "Continue". Success consumes the setup session, creates a full
session, completes the request and continues to the callback, so the user reaches
their files without signing in twice.
Username errors: "Use letters, digits, dots, dashes and underscores.", "This
username is taken."

### 7.5 Code and tokens

- One code per request, valid 60 seconds, stored only as SHA-256.
- `AuthRequestByCode` consumes the code atomically: `UPDATE … SET code_used_at =
  now WHERE code_hash = ? AND code_used_at IS NULL AND code_expires_at > now`, and
  the session must still be valid. A second use finds `code_used_at` set: delete
  every access token with this `auth_request_id`, record the repeated use
  until the request is cleaned up, then fail. Token issuance requires a
  consumed request with no repeated use. The code counts as
  used even when a later check (PKCE, secret) fails.
- The access token is opaque and belongs to the session: it expires with it and
  dies with it. No refresh tokens, no `offline_access`.
- ID token: RS256, valid 5 minutes, claims `iss sub aud exp iat auth_time nonce
  amr at_hash azp preferred_username client_id c_hash`. The last two claims
  come from the pinned provider and are advertised in discovery.
- `/userinfo` answers `sub` and `preferred_username` for a live token and updates
  `last_seen_at`; anything else fails. This is how `velad` learns about
  revocation, so it must never be cached.
- `/revoke` with an access token deletes its **session**. Unknown tokens answer
  `200`.

## 8. Using the library

Pin `github.com/zitadel/oidc/v3` v3.56.0. It provides `/authorize`,
`/authorize/callback`, `/token`, `/userinfo`, `/revoke` and `/jwks`, and nothing
else is reachable.

What this section says about the library was checked against v3.56.0 with a
prototype on 2026-12-25: requests without a challenge or with an empty method are
accepted, a dead token gives `403` from `/userinfo`, `CORSOptions(nil)` removes all
CORS headers, introspection and device authorization are served unless we block
them, and `go-oidc` accepts the resulting ID tokens. Repeat these checks when the
version changes.

### 8.1 Provider options

`op.NewProvider(config, storage, op.StaticIssuer(issuer), options…)` with

- `Config{CryptoKey, CodeMethodS256: true, SupportedScopes: ["openid", "profile"],
  AuthorizationResponseIssParameterSupported: true}`, all other fields zero;
- `op.WithCORSOptions(nil)`: **the default allows every origin with credentials**;
- `op.WithCustomEndpoints` for `authorize`, `token`, `userinfo`, `revoke`, `logout`,
  `jwks`;
- `op.WithAllowInsecure()` only with `VELA_AUTH_INSECURE=on`.

Our mux forwards exactly these paths and methods to it and answers `404` or `405`
for everything else, so introspection, device flow and the library's health
routes do not exist. `/logout` and `/healthz` belong to our own handlers: the
library has handlers at both paths, and they MUST NOT be reached.

| Path | Methods | In front of it |
| --- | --- | --- |
| `/authorize` | GET | section 7.1, steps 1 and 2 |
| `/authorize/callback` | GET | section 7.1, step 3 |
| `/token` | POST | body at most 16 KiB; `grant_type` must be `authorization_code`, else `400 {"error":"unsupported_grant_type"}` |
| `/userinfo` | GET | only the `Authorization` header; a token in the query is refused |
| `/revoke` | POST | body at most 16 KiB |
| `/jwks` | GET | none |

`/.well-known/openid-configuration` is **our own** handler, because the library
advertises flows we do not offer. It returns exactly: `issuer`,
`authorization_endpoint`, `token_endpoint`, `userinfo_endpoint`,
`revocation_endpoint`, `jwks_uri`, `scopes_supported` (`openid`, `profile`),
`response_types_supported` (`code`), `response_modes_supported` (`query`),
`grant_types_supported` (`authorization_code`), `subject_types_supported`
(`public`), `id_token_signing_alg_values_supported` (`RS256`),
`token_endpoint_auth_methods_supported` (`client_secret_basic`),
`revocation_endpoint_auth_methods_supported` (`client_secret_basic`),
`code_challenge_methods_supported` (`S256`), `claims_supported` (the claims of
section 7.5), `authorization_response_iss_parameter_supported` (`true`).

The library logs through `slog.Default()`; `authcmd` sets the default logger.
It uses the real clock: tests that go through it cannot use a fake one.

### 8.2 Client

ID and secret from the configuration, `ApplicationTypeWeb`, `AuthMethodBasic`,
response type `code`, grant type `authorization_code`, access token type
`Bearer` (opaque), ID token lifetime 5 minutes, clock skew 0, `DevMode` equal to
`VELA_AUTH_INSECURE`, `LoginURL(id)` = `/login?request=` + escaped ID,
`IDTokenUserinfoClaimsAssertion` true, no additional scopes.

### 8.3 Storage methods

| Method | Behavior |
| --- | --- |
| `CreateAuthRequest` | section 7.2, stores the row |
| `AuthRequestByID` | unexpired row; `Done()` is true when `session_id` is set and that session is a valid full one |
| `SaveAuthCode` | sets `code_hash` and expiry where `code_hash IS NULL`; zero rows is an error |
| `AuthRequestByCode` | section 7.5 |
| `DeleteAuthRequest` | returns nil without deleting; the row is needed to detect reuse |
| `CreateAccessToken` | row for the request's session; the ID is a ULID (no `:`), expiry is the session's |
| `CreateAccessAndRefreshTokens`, `TokenRequestByRefreshToken` | `oidc.ErrUnsupportedGrantType()` |
| `GetRefreshTokenInfo` | `op.ErrInvalidRefreshToken` |
| `RevokeToken` | deletes the token's session; unknown: nil |
| `TerminateSession` | nil, unreachable |
| `SigningKey`, `KeySet`, `SignatureAlgorithms` | section 9; `RS256` only |
| `GetClientByClientID` | the configured client, else a plain error |
| `AuthorizeClientIDSecret` | compares SHA-256 digests in constant time |
| `SetUserinfoFromScopes` | nil, nothing set |
| `SetUserinfoFromRequest` | `sub`, `preferred_username` for the ID token |
| `SetUserinfoFromToken` | section 7.5; the token's subject must equal the session's user |
| `SetIntrospectionFromToken`, `GetKeyByIDAndClientID`, `ValidateJWTProfileScopes` | error, unreachable |
| `GetPrivateClaimsFromScopes` | empty map |
| `Health` | database ping |

The library reports storage errors of `/userinfo` as `403`, the same as a dead
token. `velad` therefore treats `401` and `403` as "not signed in" for this request
but does not delete its session (section 14).

## 9. Keys

- Signing: RSA 2048, created at first start, stored as PKCS #8. At startup and
  daily: if the active key is older than 90 days, create a new one and set
  `retired_at` on the old one. `KeySet` returns the active key and keys retired
  less than 24 hours ago; older ones are deleted.
- `settings.crypto_key`: 32 random bytes, created once. It encrypts access tokens
  and codes. It must persist, or a restart signs everybody out.

## 10. Pages

Templates live in `internal/auth/web/templates/`, styles come from the embedded
`style.css` of `internal/index`, served under `/assets/` with a content hash.
Components and wording follow [webui-design.md](webui-design.md). No page needs
scripts. The header shows the brand and, when signed in, "Back to files" and
"Account".

| Route | Methods | Content |
| --- | --- | --- |
| `/` | GET | `303` to `/account` |
| `/login`, `/setup` | GET, POST | section 7 |
| `/account` | GET | username, password, sessions |
| `/account/username` | GET, POST | "Username", "Current password" |
| `/account/password` | GET, POST | "Current password", "New password", "Confirm password" |
| `/account/sessions/revoke` | POST | `id`, or `others=1` |
| `/logout` | GET, POST | GET asks "Sign out of Vela?", POST deletes the session, clears the cookie, shows "You are signed out." with "Continue to Vela" |
| `/healthz` | GET | database ping |
| `/assets/…` | GET | style sheet, icons |

- `/account…` without a valid full session: `303 /login`.
- Sessions table: "Signed in", "Last active", "Browser" (user agent, at most 200
  bytes, escaped), and "Sign out". The current one is marked "This session" and
  its button leads to `/logout`. A second button "Sign out all other sessions".
- After a change: notices "Username changed.", "Password changed. Other sessions
  were signed out.", "Session signed out."
- Every `POST` requires the same origin (`Sec-Fetch-Site: same-origin`, else a
  matching `Origin`) and a CSRF token
  `base64url(SHA-256("vela-auth-csrf:" + binding cookie))`. Pages set the binding
  cookie if it is missing. Bodies are limited to 8 KiB.

Headers of all pages: `Cache-Control: no-store`, `X-Content-Type-Options:
nosniff`, `X-Robots-Tag: noindex, nofollow`, `Referrer-Policy: same-origin` (with
`no-referrer` browsers send `Origin: null`, which breaks the origin check), and

```text
default-src 'none'; style-src 'self'; img-src 'self' data:; base-uri 'none';
form-action 'self' <client URL>; frame-ancestors 'none'
```

**`form-action` must contain the client origin.** Chromium applies it to every
redirect that follows a form submission, and `POST /login` ends at `velad`'s
callback. With `'self'` alone, sign-in silently stops at a blank page there.

## 11. Directory lookup

`POST /directory/lookup`, HTTP Basic with the client's ID and secret, form field
`username`. Answers `200 {"sub":"…","preferred_username":"…"}` for an existing
account that is not disabled, `404 {"error":"not_found"}` otherwise, `401` for a
wrong secret. `velad` needs it because names are not stable: sharing with "bob"
must reach the account that has this name **now**.

## 12. Administration

### 12.1 Socket

Unix socket, mode 0600, in a directory with mode 0700. A stale socket file is
removed only if connecting to it is refused; a live one is an error. HTTP on
it: `POST /users/{operation}`, JSON, body at most 4 KiB, unknown fields refused.
Errors: `400 invalid_username`, `404 unknown_user`, `409 username_taken`, `500
internal`, as `{"error":"CODE"}`. Malformed requests receive
`400 invalid_request`.

User DTO: `id`, `username`, `status`, `created_at`, `last_login_at`,
`temporary_expires_at`, `sessions` (live full sessions). Unset timestamps
are JSON null, and an empty list returns `users: []`. `create` and `reset-password` add
`temporary_password`. Every successful answer also carries `issuer`.

### 12.2 Commands

`velad user create|info|disable|enable|reset-password|revoke-sessions NAME` and
`velad user list`. `VELA_AUTH_SOCKET` names the socket. Exit status 1 with one line
on stderr for every failure, for example `velad: no account named "bob"`.

```text
User created

Username            alice
User ID             01jg...
Temporary password  dGhpcy1pcy1hbi1leGFtcGxl...
Expires             2026-12-26 10:00 UTC
Password change     required at first sign-in
```

`list` prints a table: `ID`, `USERNAME`, `STATUS`, `LAST SIGN-IN`. The temporary
password goes to stdout only and is never logged. What `create` does in `velad`'s
own database is specified in ACC section 9.

## 13. Logging

One line per request: method, route name, status, duration, IP, request ID.
Never: query strings, cookies, bodies, tokens, codes, passwords, or a **submitted
username** (people type passwords into the wrong field). Security events carry the
account ID when it is known: `sign_in`, `sign_in_failed`, `setup_done`,
`password_changed`, `username_changed`, `session_revoked`, `code_reused`.

The reference nginx server for this host disables the error log and uses the
query-free access format, because request lines carry codes and request IDs.

---

# Part B: `velad` as the client

## 14. Sign-in modes

| Variable | Default | Meaning |
| --- | --- | --- |
| `VELA_WEB_AUTH_MODE` | `key` | `key` or `oidc`; used only with `VELA_WEB_AUTH=on` |
| `VELA_OIDC_ISSUER` | empty | issuer origin, required for `oidc` |
| `VELA_OIDC_CLIENT_ID` | `vela` | client ID |
| `VELA_OIDC_CLIENT_SECRET_FILE` | empty | required for `oidc`; at least 32 characters |

An `http` issuer is accepted only with `VELA_WEB_INSECURE_COOKIE=on` and a
loopback host as in section 1.2.

In `oidc` mode:

- `GET /_vela/login` answers `303` to `/_vela/auth/login` with the same `next`. The
  key form does not exist and `POST` is `405`.
- Only account sessions count. At startup, `velad serve` deletes all key sessions
  in `oidc` mode and all account sessions in `key` mode, so switching back and
  forth never revives an old session. `velad session revoke-all` deletes both.
- REST and CLI keep using API keys, unchanged.

`velad` starts and serves public files while the provider is down. Discovery runs
at the first sign-in or session check, is retried until it succeeds, and is then
kept. HTTP client: 5 seconds in total, no redirects, responses at most 1 MiB.

## 15. Starting

`GET /_vela/auth/login?next=/path/`:

1. Generate `state`, `nonce` and the PKCE verifier: 32 random bytes each,
   base64url.
2. Set the cookie `__Host-vela_oidc_` + the first 16 characters of
   `base64url(SHA-256(state))`, value `base64url(JSON{state, nonce, verifier, next,
   exp})`, `Max-Age` one hour, `Secure`, `HttpOnly`, `SameSite=Lax`, `Path=/`.
   Insecure mode drops the prefix and `Secure`. One cookie per attempt lets several
   tabs sign in at once. `next` passes `safeNext`; over 1024 bytes it becomes `/`.
3. `303` to the authorization endpoint with `response_type=code`, `scope=openid
   profile`, `code_challenge_method=S256`.

If discovery fails: `503`, "Sign-in is unavailable", "Try again in a moment."

Nothing is stored in the database at this point, so anonymous requests cannot
fill it. The cookie needs no signature: it only has to match itself, and its
`__Host-` prefix keeps other hosts from planting one.

## 16. Callback

`GET /_vela/auth/callback`, in this order. From step 3 on, every outcome also
deletes the attempt's cookie. Every failure is a themed page with the link
"Sign in"; provider error texts are never shown, only logged as their code.

1. `state` is 43 base64url characters; find its cookie. Missing: `400` "This
   sign-in has expired", "Start again."
2. Decode the cookie, compare `state` in constant time, check `exp`.
3. An `error` parameter: `400` "Sign-in was canceled".
4. `iss` must be present and equal the issuer exactly.
5. Exchange the code with the verifier and the client secret (Basic).
   `4xx`: `400` "Sign-in failed". Network error or `5xx`: `503`.
6. Verify the ID token: signature, issuer, audience, expiry, algorithm `RS256`;
   `nonce` equal in constant time; `azp` empty or equal to the client ID;
   `at_hash` matches the access token; `sub` not empty.
7. Call userinfo with the access token; its `sub` must equal the ID token's.
8. `Service.EnsureAccount(issuer, sub, preferred_username)` (ACC section 3).
9. Delete this browser's previous session row, create a new one with a new random
   ID, set the session cookie.
10. `303` to `next`. If `next` is `/`, go to the account's personal space.

## 17. Session

`account_sessions` stores the SHA-256 of the cookie value, the account, the access
token, and times. The token is stored as is: it can only ask who the session
belongs to, and the database already holds stronger secrets. Expiry is the
earlier of `VELA_WEB_SESSION_MAX` and the token's expiry; the idle timeout is that
of key sessions.

On every request that carries the cookie, except assets, `robots.txt`, `favicon`,
`healthz`, `/s/` and `/api/`:

1. Look up the row; check both timeouts. Invalid: anonymous.
2. `GET` userinfo with the access token, 3 seconds, no cache of any kind.

| Answer | Meaning |
| --- | --- |
| `200`, `sub` equals the account's subject | signed in; store a changed `preferred_username` |
| `200` with another `sub` | anonymous; log an error |
| `401`, `403` | anonymous; keep the row (section 8.3), cleanup removes it at expiry |
| network error, timeout, other status | **unavailable** |

3. Load the account's access (ACC section 4). All results are cached for the rest
   of this request only.

Unavailable: the request is answered `503` "Sign-in is unavailable", "Your files
are safe. Try again in a moment.", `Retry-After: 5`, for every route on which the
session matters. It is never treated as signed in, and not silently as anonymous
either: that would look as if the user's files were gone.

Long uploads: after the body has been read and before the transaction, the
session is checked again (`UploadInput.BeforeCommit`); the transaction then reads
the grants again (ACC section 4.4).

## 18. Signing out

`POST /_vela/logout`, same origin: delete the row, clear the cookie, then call
`/revoke` with the access token. That ends the sign-in session as well, so "sign
in" asks for a password again. This happens on the back channel on purpose: a
redirect to the provider after a form post would be blocked by `form-action
'self'`, which stays unchanged in `velad`.

If the provider cannot be reached: `503` page "Signed out of Vela", "The sign-in
service did not answer and may still remember you. Sign out there as well.", with
a link to `<issuer>/logout`.

Rule: `velad` never answers a `POST` with a redirect to another origin.

## 19. Tests

- In-process: both servers on loopback listeners, driven by a cookie jar per
  host. Covers the whole of sections 3 to 7 and 14 to 18, including every row of
  every table.
- Names like `auth.localhost` resolve in browsers and through Docker network
  aliases, but not in Go on every host. Go tests on the host use a `DialContext`
  that maps them to the loopback listener.
- Protocol negatives, one test each: missing challenge, `plain`, foreign
  binding cookie, reused code, expired code, wrong verifier, wrong secret, wrong
  redirect URI, changed `iss`, changed nonce, wrong audience, unknown key ID,
  token of a revoked session, callback without cookie, two tabs at once.
- Logs of the complete suite are searched for every password, token, code,
  cookie value and submitted username.
