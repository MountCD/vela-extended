# Plan 06: Passkeys

**Goal:** people can add passkeys to their account and sign in with them. Passwords
keep working, with and without scripts.

**Branch:** `plan/06-passkeys`, from `master` after plan 05.

**Specifications:** [PK](../specs/passkeys.md) (complete),
[AUTH](../specs/vela-auth.md) sections 3 to 7 and 10.

**Architecture:** one package around the WebAuthn library. Ceremonies are rows that
can be used once and belong to one browser. A passkey sign-in ends in the same
function that a password sign-in ends in, so sessions, tokens and revocation
need nothing new.

## Global constraints

- Security critical. **Stop** rather than improvise.
- New dependency `github.com/go-webauthn/webauthn` v0.18.2, in `vela-auth` only;
  extend the test in `internal/archtest`. Justify it in AGENTS.md.
- `velad` does not change in this plan, except for one line of output in
  `velad user info`.
- The CSP changes only on the three pages PK 6 names.
- Never tell whether a credential or an account exists.

---

## Stage 6.1: Storage and ceremonies (critical)

Read PK 1, 2, 4, 4.1, 7.

### Task 6.1.1: Tables

**Files:** `internal/auth/store/migrations/0002_passkeys.sql`,
`internal/auth/store/passkeys.go`, `internal/auth/model`

- [ ] SQL of PK 2. Methods: insert, list by user, find by credential ID, update after
  use, rename, delete (each with the user ID in the condition), count, delete all
  of a user; ceremonies: insert, consume (`DELETE … RETURNING`), cleanup.
- [ ] `ResetPassword` deletes passkeys in its transaction.

**Tests:** migration of a database from plan 03; consuming twice, and from 20
goroutines; rename and delete with a foreign user ID change nothing; reset
removes passkeys; deleting a session removes its ceremonies.

- [ ] Commit: `feat(auth): storage for passkeys`

### Task 6.1.2: Ceremonies

**Files:** `internal/auth/passkey/{passkey.go,authenticator_test.go}`

**Produces:**

```go
BeginRegistration(ctx, session Session, binding string) (options any, ceremonyID string, err error)
FinishRegistration(ctx, session Session, binding, ceremonyID, name string, body []byte) (Passkey, error)
BeginLogin(ctx, binding string) (options any, ceremonyID string, err error)
FinishLogin(ctx, binding, ceremonyID string, body []byte, in SignInMeta) (Session, string, error)
BeginConfirm(ctx, session Session, binding string) (options any, ceremonyID string, err error)
FinishConfirm(ctx, session Session, binding, ceremonyID string, body []byte) error
```

- [ ] Library configuration of PK 1; timeouts with `Enforce: true`.
- [ ] `FinishLogin` in the order of PK 4.1. Session creation goes through the
  function that `SignIn` uses, with the generation guard; split that function if
  needed, do not copy it.
- [ ] A software authenticator for tests: creates a key pair, signs with chosen
  origin, RP ID, challenge, flags, counter and user handle.

**Tests:** all negatives of PK 8, first point, each once for registration, sign-in
and confirmation where it applies; the 11th passkey; the same device twice; every
failure of `FinishLogin` returns the same error value.

- [ ] Commits: `test(auth): software authenticator`, `feat(auth): passkey
  ceremonies`

**Review questions**

1. For each value in a client's answer: which value of ours is it compared with, and
   where?
2. Can a ceremony of one kind finish another kind, or one of another user or
   browser?
3. Is user verification checked in the flags, or only requested?

---

## Stage 6.2: Managing passkeys

Read PK 3, 4, 5, 6.

### Task 6.2.1: Recent confirmation

- [ ] `/account/confirm` with the password (form, works without scripts); passkey
  confirmation is added in 6.2.3. `auth_time` of the session is updated.

**Tests:** 4:59 and 5:01 minutes; each protected route leads there and back;
unknown `next` is ignored; throttled like every password check.

- [ ] Commit: `feat(auth): recent confirmation for sensitive changes`

### Task 6.2.2: Endpoints and page

- [ ] JSON endpoints of registration; section "Passkeys" on the account page;
  rename and remove with their confirmation page.

**Tests:** content type, origin, token, size, without a session, without recent
confirmation; texts; names of 0, 64 and 65 characters and with markup; removing a
passkey keeps sessions.

- [ ] Commit: `feat(auth): manage passkeys`

### Task 6.2.3: Script

**Files:** `internal/auth/web/assets/passkey.js`, templates, middleware (CSP)

- [ ] PK 6. The script adds the buttons; without scripts or without
  `PublicKeyCredential` nothing is visible. Rules of DND 1 for modules apply.
- [ ] Texts for failures as in PK 5, mapped from the exception's `name`
  (`NotAllowedError`, `InvalidStateError`, others).

**Tests:** exact CSP per page; the other pages have no script source; browser test
for adding a passkey with the virtual authenticator.

- [ ] Commit: `feat(auth): add passkeys in the browser`

**Review questions**

1. Can somebody with an open, unattended browser add a permanent key?
2. Does any other page than the three named ones allow scripts now?

---

## Stage 6.3: Signing in with a passkey

### Task 6.3.1: Sign-in

- [ ] Endpoints and button of PK 4 and 5; completion of the OIDC request; `amr` in
  the ID token.

**Tests:** sign-in inside a flow from `velad` ends in the personal space; without a
flow at `/account`; disabled and pending account; request of another browser;
expired request → page of AUTH 7.1; `force_login`; IP throttling; the answer's
`location` for hostile request IDs.

- [ ] Commit: `feat(auth): sign in with a passkey`

### Task 6.3.2: Administration

- [ ] Number of passkeys in the socket's DTO and `velad user info`; text of
  `reset-password`: "All sessions and passkeys were removed."

- [ ] Commit: `feat(velad): show and reset passkeys`

**Review questions**

1. Compare all failure answers of sign-in: status, body, time.
2. Does revocation (disable, revoke, reset) end sessions begun with a passkey in the
   same way?

---

## Stage 6.4: Browser tests and documentation

### Task 6.4.1: Browser tests

- [ ] `test/webui/passkey.spec.js` with the scenario of PK 8, second point, against
  the stand's host `auth.localhost`. The complete path through `velad` once in
  `make test-oidc`.
- [ ] Commit: `test(webui): passkeys with a virtual authenticator`

### Task 6.4.2: Documentation

- [ ] `docs/vela-auth.md`: passkeys, recovery, **changing the issuer's host invalidates
  all passkeys**; webui-design section 11: the exception for scripts; AGENTS.md;
  PK status; CHANGELOG.
- [ ] Commit: `docs(auth): passkeys`

**Stage checks:** the whole table of the README.

---

## Plan review

Beyond the README rules:

1. Compare the server with the verification steps of WebAuthn Level 3, sections 7.1
   and 7.2. For each step: done by the library, by us, or not. Give the place.
2. Read the library's changes since v0.18.2 for security fixes.
3. Attempt: a phishing origin, a related subdomain, replay of a recorded answer,
   swapping users between begin and finish, adding a passkey to a foreign account.
4. Test by hand with one real device or password manager, if the owner can provide
   it; otherwise note that it is missing.
