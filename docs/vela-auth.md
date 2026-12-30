# Vela Auth

`vela-auth` is Vela's standalone account server. It keeps account data in a
private SQLite database and serves browser sign-in and account management.
Its OpenID Connect provider supports one configured relying party and the
authorization-code flow with PKCE S256. `velad user` administers accounts
over a local Unix socket. Connecting account identities to file spaces is
tracked separately in [Plan 04](plans/04-accounts-and-personal-spaces.md).

## Configuration

Flags take precedence over environment variables, which take precedence over
defaults. The issuer and Vela URL are distinct origins without paths. HTTPS
is required except in explicit loopback development mode. The client redirect
URI is the Vela origin followed by `/_vela/auth/callback`.

| Environment variable | Default | Purpose |
| --- | --- | --- |
| `VELA_AUTH_LISTEN` | `:9090` | HTTP listener |
| `VELA_AUTH_ISSUER` | Required | Public origin of the account server |
| `VELA_AUTH_CLIENT_URL` | Required | Public origin of the file server |
| `VELA_AUTH_CLIENT_ID` | `vela` | Identifier of the sole OIDC client |
| `VELA_AUTH_CLIENT_SECRET_FILE` | Required | File containing the client secret |
| `VELA_AUTH_DB` | `/data/auth.sqlite` | Account database |
| `VELA_AUTH_SOCKET` | `/socket/admin.sock` | Local administration socket |
| `VELA_AUTH_TRUSTED_PROXIES` | `127.0.0.0/8,::1/128` | Peers allowed to supply forwarded request metadata |
| `VELA_AUTH_SESSION_IDLE` | `7d` | Full-session idle limit |
| `VELA_AUTH_SESSION_MAX` | `30d` | Full-session absolute lifetime |
| `VELA_AUTH_INSECURE` | `off` | Plain HTTP loopback development |
| `VELA_AUTH_SITE_TITLE` | `Vela` | Site title on account pages |
| `VELA_AUTH_LOG_LEVEL` | `info` | Diagnostic verbosity |
| `VELA_AUTH_LOG_FORMAT` | `json` | Structured JSON or text logging |

See [configuration definitions](../internal/auth/config/config.go) for the
corresponding flags and validation.

## Endpoints

| Surface | Routes |
| --- | --- |
| Account pages | `/`, `/login`, `/setup`, `/account`, `/account/username`, `/account/password`, `/logout` |
| Browser session removal | `POST /account/sessions/revoke` |
| OIDC | `/.well-known/openid-configuration`, `/authorize`, `/authorize/callback`, `/token`, `/userinfo`, `/revoke`, `/jwks` |
| Service checks and lookup | `GET /healthz`, `POST /directory/lookup` |
| Local administration | `POST /users/{operation}` on the Unix socket |

Account pages require a full session. Browser form submissions require a
same-origin request and a CSRF token associated with the browser binding.
OIDC authorization requests are tied to the same binding before an
authorization code can be issued. Browser pages work without JavaScript.

## Operations

- `vela-auth backup --out FILE` creates a new SQLite snapshot. Its output
  includes credentials, sessions and key material, so store it as private
  data. Keep a copy of the separately configured client-secret file with the
  deployment's secret backups.
- Signing keys are generated at startup when needed and rotated after 90
  days. Retired verification keys remain in JWKS for 24 hours. The
  provider's encryption key persists in the database across restarts.
- `velad user reset-password NAME` revokes existing sessions and issues a
  temporary password for first-time setup. New accounts also start with a
  temporary password. It is printed once on stdout. Administrators can
  disable accounts or revoke all their sessions through `velad user`.
- Users can rename their account, rotate their password or sign out sessions
  from `/account`. A rename preserves the account ID and existing sessions.
  A password change rotates the current cookie and invalidates the other
  sessions and the tokens they authorized.

## Limits and privacy

Browser forms accept up to 8 KiB. Administration socket requests accept up
to 4 KiB. OIDC token and revocation requests accept up to 16 KiB.
Temporary passwords expire after 24 hours. A setup session lasts up to 10
minutes and ends no later than its temporary password. Authorization requests
last up to 30 minutes, codes 60 seconds and ID tokens five minutes. Access
tokens depend on the full session that issued them.

Password verification shares per-address and per-account throttles.
`/directory/lookup` applies the address throttle to failed client
authentication. Request logs omit query strings, submitted usernames,
passwords, cookies, authorization codes and tokens. Security events identify
accounts by their stable ID.

The [AUTH specification](specs/vela-auth.md) defines the wire contracts,
rate limits and session lifecycle.
