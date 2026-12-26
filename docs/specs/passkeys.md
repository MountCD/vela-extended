# Passkeys

Status: accepted, not implemented. Implemented by
[plan 06](../plans/06-passkeys.md). Short name in plans: **PK**.

Passkeys are an additional way to sign in to [Vela Auth](vela-auth.md) (AUTH).
Everything here happens in `vela-auth`; `velad` is not involved. The password
remains and always works without scripts, so losing every passkey never locks
anybody out.

MUST, SHOULD and MAY have their usual meaning. Texts in quotation marks are part
of the contract.

## 1. Relying party

Library: `github.com/go-webauthn/webauthn` v0.18.2, imported only by
`internal/auth/passkey`.

| Setting | Value |
| --- | --- |
| `RPID` | host of `VELA_AUTH_ISSUER`, without port |
| `RPOrigins` | exactly the issuer origin |
| `RPDisplayName` | `VELA_AUTH_SITE_TITLE` |
| resident key | required: sign-in works without a username |
| user verification | required, in both ceremonies |
| attestation | none |
| timeouts | 5 minutes, enforced on the server |

Changing the issuer's host makes all passkeys useless. The configuration
reference MUST say so.

The user handle (`WebAuthnID`) is the account ID as bytes: stable, opaque, not
personal. `WebAuthnName` and `WebAuthnDisplayName` are the username.

## 2. Storage

```sql
-- 0002_passkeys.sql
CREATE TABLE passkeys (
    id            TEXT    PRIMARY KEY,
    user_id       TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    credential_id BLOB    NOT NULL UNIQUE,
    credential    BLOB    NOT NULL, -- JSON of webauthn.Credential
    name          TEXT    NOT NULL,
    created_at    INTEGER NOT NULL,
    last_used_at  INTEGER
) STRICT;
CREATE INDEX passkeys_user ON passkeys (user_id);

CREATE TABLE ceremonies (
    id           TEXT    PRIMARY KEY,
    kind         TEXT    NOT NULL CHECK (kind IN ('register', 'login', 'confirm')),
    binding_hash BLOB    NOT NULL,
    session_id   TEXT    REFERENCES sessions (id) ON DELETE CASCADE,
    data         BLOB    NOT NULL, -- JSON of webauthn.SessionData
    expires_at   INTEGER NOT NULL
) STRICT;
```

A ceremony is used once: the finishing request deletes the row in the same
statement that reads it (`DELETE … RETURNING`) and fails when nothing comes back,
when it has expired, or when the browser binding (AUTH section 7.1) or the session
differ. At most 10 passkeys per account.

## 3. Recent confirmation

Adding, renaming and removing passkeys requires that `sessions.auth_time` is at
most 5 minutes old. Otherwise the account page leads to `/account/confirm`,
which asks for the password or a passkey, sets `auth_time` and returns. A stolen
unlocked browser alone must not be enough to add a permanent key.

`next` on that page is a fixed name (`passkeys`), not a URL.

## 4. Endpoints

JSON over `POST`, `Content-Type: application/json`, body at most 64 KiB, same
origin, CSRF token in `X-Vela-CSRF`. Errors: `{"error":{"code":…,"message":…}}`.

| Path | Needs | Does |
| --- | --- | --- |
| `/passkeys/register/begin` | full session, recent confirmation | options and ceremony ID; existing credentials are excluded |
| `/passkeys/register/finish` | same session | verifies, stores with `name` |
| `/passkeys/login/begin` | binding cookie | options without a credential list, ceremony ID |
| `/passkeys/login/finish` | same browser | verifies, creates a full session with `amr=hwk`, completes `request`, answers `{"location":"/authorize/callback?id=…"}` or `/account` |
| `/passkeys/confirm/begin`, `/finish` | full session | like sign-in, but only for the session's own user; sets `auth_time` |

Forms, without scripts: `POST /account/passkeys/rename` (`id`, `name`) and `POST
/account/passkeys/remove` (`id`), both with recent confirmation.

### 4.1 Verifying sign-in (critical)

1. Consume the ceremony of kind `login`, check the browser binding.
2. `ValidatePasskeyLogin`: the handler finds the credential by its raw ID, loads
   its user, and requires that the user handle in the response equals this
   user's ID.
3. Refuse accounts that are not `active`, with the same answer as an unknown
   credential: `401 {"code":"not_accepted"}` "This passkey was not accepted."
4. If the returned credential has `Authenticator.CloneWarning`, refuse in the
   same way and log `passkey_clone_warning` with account and passkey ID.
5. In one transaction, guarded by the user's `generation` as for passwords: store
   the updated credential, set `last_used_at`, create the session.
6. Failures consume the IP bucket of AUTH section 5.

The answer never tells whether a credential exists. The begin endpoint never
lists credentials, because it is asked before anybody has signed in.

`location` in the answer is built by the server from constants and the request
ID. The script navigates only to a path that starts with a single `/`.

## 5. Pages

Sign-in page: above the form, inserted **by the script** only if
`PublicKeyCredential` exists: button "Sign in with a passkey", then a divider with
the text "or". Without scripts the page is the password form alone.

Account page, section "Passkeys": a `.table` with Name, Added, Last used, and
"Rename", "Remove"; empty: "No passkeys yet." The script adds "Add passkey". The
name field is prefilled with "Passkey 1", "Passkey 2", and so on; 1 to 64
characters after trimming.

Removing asks for confirmation on its own page: "Remove NAME?", "You can no longer
sign in with it. Sessions that are already open stay signed in.", button "Remove
passkey".

Client-side texts: canceled or timed out "The passkey request was canceled.";
already registered "This device already has a passkey for your account."; other
"The passkey could not be used. Try again or use your password."

## 6. Script

`internal/auth/web/assets/passkey.js`, one module, loaded only on the sign-in,
account and confirm pages. On these pages only, the CSP gains `script-src 'self'`
and `connect-src 'self'`. The module converts between base64url and
`ArrayBuffer` itself (two small functions) and does not rely on
`parseCreationOptionsFromJSON` or `toJSON`, which older browsers lack. No
conditional UI, no autofill integration in this version.

This is the documented exception to "every task works without scripts" in
webui-design section 7: WebAuthn has no form equivalent. Record it in section 11
there.

## 7. Recovery

- `velad user reset-password` deletes all passkeys and all sessions of the account
  in the same transaction as the password change.
- Changing the password by the user keeps passkeys and ends other sessions.
- `velad user info` shows the number of passkeys.

## 8. Tests

- Unit and HTTP tests use a software authenticator written for tests (ES256 key,
  `none` attestation), so all negatives can be produced: wrong origin, wrong RP ID
  hash, wrong challenge, missing user verification, foreign user handle, reused
  ceremony, expired ceremony, foreign browser binding, disabled account, pending
  account, counter going backwards.
- Browser tests use Chromium's virtual authenticator through the DevTools protocol
  (`WebAuthn.addVirtualAuthenticator` with `ctap2`, `internal`, resident key and
  user verification): register, sign out, sign in with the passkey, rename,
  remove, sign-in after removal fails, password sign-in with scripts off.
