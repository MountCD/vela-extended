# Vela Auth and user access

Status: implementation target. The independent vela-auth process owns an
SQLite database for accounts, sessions, credentials, clients and signing keys.
Use separate migrations from velad. Keep both binaries pure Go. Use maintained
OIDC and WebAuthn libraries and isolate their dependencies from the CLI.

## Accounts

Only velad user may provision accounts. Use an administrator-only Unix socket
in a private directory. Support create, list, info, disable, enable,
reset-password and revoke-sessions. Generate a random temporary password,
display once and expire after 24 hours. Store salted Argon2id hashes. Limit
attempts by source and account. Require a new password of at least 15 characters
before issuing authorization codes. Allow an optional unique login change.
Use a stable ID for the subject. Make provisioning retryable by subject.
Reset revokes sessions and passkeys. Account settings allow reauthentication,
login and password changes, session listing and revocation.

## Protocol

VELA_WEB_AUTH_MODE defaults to key. In oidc mode accept only account sessions
in the browser. Configure VELA_OIDC_ISSUER, VELA_OIDC_CLIENT_ID and
VELA_OIDC_CLIENT_SECRET_FILE. Use separate HTTPS origins and host-only cookies.
Expose discovery, authorize, token, userinfo, jwks, logout and account.
The client uses /_vela/auth/login and /_vela/auth/callback. Register exact
redirect URIs. Use authorization code with S256 PKCE, one-use state and nonce.
Validate issuer, subject, audience, signature and expiry. Keep credentials
server-side. Exclude secrets, codes and queries from logs. Check session
status on each protected request and fail closed on provider failure.
Keep API keys for REST and CLI.

## Access

Map issuer and subject to an immutable local ID. Store spaces and grants in
Vela SQLite. Reserve collision-free prefixes and expose My files, Shared,
Trash and Account. The owner has rw on a private personal space, including
an empty root. Administrators manage shared roots and grants through velad
user share create, grant, revoke and grants. Owners may grant ro or rw on
subfolders by exact login through Share. Resolve the most specific grant,
preserve owner rights and disallow delegation by recipients. Protect shared
roots from recipient removal or relocation. Update grants with folder moves.
Check every path in recursive and batch operations, including trash and targets.
Enforce private visibility and deny signed links for personal data across all
transports. Only administrative shared spaces allow publication. Confirm
cross-space transfers and reset visibility to private. Recheck grants on
every request and before committing writes.

## Local integration

Build Dockerfile.auth with make build-auth and make docker-auth. Use Docker CLI,
loopback ports, isolated data and generated secrets. Use distinct hostnames
for cookie isolation. Provide make dev-auth for persistent development and
make test-oidc and make test-webui for isolated CI runs with cleanup.
Cover first login, rename, revocation, provider failure, overlapping grants,
cross-space moves, symlinks, trash and API compatibility. After password
login works, add optional WebAuthn registration after reauthentication,
passwordless login, device names, timestamps and removal. Test with a
virtual authenticator. Keep password login script-free.
