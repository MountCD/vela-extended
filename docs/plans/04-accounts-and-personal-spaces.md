# Plan 04: Accounts and personal spaces

**Goal:** `velad` signs people in through Vela Auth, and each account has a private
space "My files" with everything plan 01 and 02 offer.

**Branch:** `plan/04-accounts-and-personal-spaces`, from `master` after plans 02 and
03.

**Specifications:** [ACC](../specs/user-access.md) sections 1 to 6, 9.1 and 11,
[AUTH](../specs/vela-auth.md) part B (sections 14 to 19),
[MGT](../specs/webui-management.md) sections 2 and 6.

**Architecture:** access is computed by a pure package from data that is read on
every request. The old way to check a path is removed from the code, so the
compiler finds every place that needs a decision. One function enforces privacy
for every write.

## Global constraints

- Security critical throughout. **Stop** rather than improvise.
- `VELA_WEB_AUTH_MODE=key` is the default. In this mode, and for all API keys, every
  test of `master` passes **unchanged**. A changed expectation in an existing test
  is a finding, not a fix.
- New dependencies of `velad`: `github.com/coreos/go-oidc/v3` v3.22.0 and
  `golang.org/x/oauth2`. The CLI links neither.
- No access decision outside `internal/access` and `internal/service`.
- Grants exist in the types from the start, but the table and commands come with
  plan 05. Until then every account has an empty grant list.

---

## Stage 4.1: Access rules and database (critical)

Read ACC 1 to 4.3.

### Task 4.1.1: Package `access`

**Files:** `internal/access/{access.go,access_test.go}`, `internal/archtest`

- [ ] ACC 4.1 to 4.3, with grants fully implemented. `internal/access` may import only
  `api`.

**Tests:** the vector table of ACC 4.2 literally, as one Go table. `Locate`: home,
nested grants (the outermost wins), personal grant of another account, root
grant, none. A property test with 10000 random sets and paths compares `Level`
with a slow, obviously correct version in the test (iterate all grants, no
shortcuts) and checks: `Level` of a path inside `Home` is `Owner`; adding a grant
outside a personal space never changes a level inside it; no level without a
grant or home.

- [ ] Commit: `feat(access): resolve levels from homes and grants`

### Task 4.1.2: Tables and repositories

**Files:** `internal/store/migrations/0008_accounts.sql`,
`internal/store/accounts.go`, `internal/domain/domain.go`,
`internal/service/deps.go`, tests

**Produces:** domain types `Account{ID, Issuer, Subject, Name string; CreatedAt,
UpdatedAt time.Time}`, `Space{Prefix, Kind, AccountID string; CreatedAt}`,
`AccountSession{IDHash []byte; AccountID, AccessToken string; CreatedAt,
LastSeenAt, ExpiresAt}`; reader methods `AccountByIdentity`, `AccountByID`,
`SpaceByAccount`, `Spaces`, `HomesPrefix`, `AccountSessionByHash`; writer methods
`InsertAccount`, `UpdateAccountName`, `InsertSpace`, `SetHomesPrefix`,
`InsertAccountSession`, `TouchAccountSession`, `DeleteAccountSession`,
`DeleteAccountSessions`, `DeleteStaleAccountSessions`.

- [ ] SQL exactly as in ACC 2. `Spaces` returns all rows ordered by prefix; shared
  spaces are few, personal ones as many as accounts: add `SpacesOverlapping(ctx,
  prefix)` for the checks that run on every write.
- [ ] In the same migration, add saved-directory and directory trash member
  tables and repositories (ACC 3.1 and 8). Keep file and symlink trash rows
  compatible. Index saved prefixes and directory trash group IDs.

Repository signatures use `ctx context.Context` as the first argument.
The types below are from `domain`. Empty account IDs map to SQL NULL for
shared spaces and key-created directories. Missing single rows return
`domain.ErrNotFound`, except an unclaimed homes root returns an empty string.
Within queries include the exact prefix and descendants, ordered by prefix
then ID. Overlap includes ancestors. The homes root is inserted only once.

```go
AccountByIdentity(ctx context.Context, issuer, subject string) (domain.Account, error)
AccountByID(ctx context.Context, id string) (domain.Account, error)
SpaceByAccount(ctx context.Context, id string) (domain.Space, error)
Spaces(ctx context.Context) ([]domain.Space, error)
SpacesOverlapping(ctx context.Context, prefix string) ([]domain.Space, error)
HomesPrefix(ctx context.Context) (string, error)
AccountSessionByHash(ctx context.Context, hash []byte) (domain.AccountSession, error)
SavedDirectoryByPrefix(ctx context.Context, prefix string) (domain.SavedDirectory, error)
SavedDirectoriesWithin(ctx context.Context, prefix string) ([]domain.SavedDirectory, error)
DirectoryTrashGroup(ctx context.Context, id string) ([]domain.DirectoryTrashEntry, error)
DirectoryTrashWithin(ctx context.Context, prefix string) ([]domain.DirectoryTrashEntry, error)

InsertAccount(ctx context.Context, a domain.Account) error
UpdateAccountName(ctx context.Context, id, name string, at time.Time) error
InsertSpace(ctx context.Context, space domain.Space) error
SetHomesPrefix(ctx context.Context, prefix string) error
InsertAccountSession(ctx context.Context, session domain.AccountSession) error
TouchAccountSession(ctx context.Context, hash []byte, at time.Time) error
DeleteAccountSession(ctx context.Context, hash []byte) error
DeleteAccountSessions(ctx context.Context, accountID string) (int, error)
DeleteStaleAccountSessions(ctx context.Context, now, idleCutoff time.Time) (int, error)
InsertSavedDirectory(ctx context.Context, dir domain.SavedDirectory) error
UpdateSavedDirectoryPrefix(ctx context.Context, id, prefix string) error
DeleteSavedDirectory(ctx context.Context, id string) error
InsertDirectoryTrash(ctx context.Context, entry domain.DirectoryTrashEntry) error
DeleteDirectoryTrash(ctx context.Context, id string) error
```

Stale account sessions expire at or before now or were last seen before
idleCutoff. Stage 4.5 integrates the two member types for group operations.

**Tests:** migration from a `v0.11.1` database with objects, trash, links and
sessions; constraints; each method; backups contain the new tables; older
file-only groups are still listed, restorable and purgeable.

- [ ] Commit: `feat(store): accounts, spaces and account sessions`

### Task 4.1.3: `EnsureAccount`

**Files:** `internal/service/accounts.go`, `internal/config`, tests

- [ ] ACC 3, including `VELA_HOMES_PREFIX` and the startup check.

**Tests:** first account claims; each conflict separately (object below, object at
the path, trash entry, policy, an empty key-created saved directory below the
proposed root, a saved directory trash member); second account; same identity twice; name
change; 20 parallel calls for the same identity give one account; same subject
with another issuer gives another account; a changed setting stops `serve`.

- [ ] Commit: `feat(service): create accounts with a personal space`

**Review questions**

1. Recompute five vectors by hand from the pseudocode, then compare the code.
2. Find a set of grants for which `Level` and the sentence "the most specific grant
   wins, and nothing reaches into personal spaces" disagree.
3. Can an existing installation lose access to files because of the homes root?

---

## Stage 4.2: Principal (critical)

Read ACC 4.4, MGT 2.3. This stage changes no behavior for keys.

### Task 4.2.1: Replace `checkPath`

**Files:** all of `internal/service` that calls `checkPath`, `require` or reads
`p.Prefix`

- [ ] Add `allow`, `canRead`, `keyOnly`, `actor`; delete `checkPath`. Work through the
  compiler errors. For each call, the needed scope is the one the function
  `require`s today; write it down per call in the commit message.
- [ ] Pass the principal, not the prefix, to `objectDTO`, `symlinkTargetDTO`,
  `targetVisibleTo`, `symlinksAffected`, `linkLeadsOutside`, `sessionMayFollow` and
  `trashDTO`. After this task `p.Prefix` is read only in `principal.go`, in listing
  queries of keys-only methods, and in `webview.go` for key sessions. Add a test to
  `internal/archtest` that parses `internal/service` and fails for any other
  file.
- [ ] First line `keyOnly()` in every method the table in ACC 4.4 marks "keys
  only". Add `TestEveryMethodDeclaresItsPrincipal`: by reflection, list all
  exported methods of `Service` with a `Principal` parameter and compare with a
  table in the test; a new method without an entry fails. For "keys only"
  entries, call them with an account and expect `ErrForbidden`.

**Tests:** all existing ones, unchanged.

- [ ] Commits: `refactor(service): name the needed right for every path`,
  `feat(service): refuse accounts where only keys are allowed`

### Task 4.2.2: Accounts in `current`

- [ ] For accounts, `current` loads account, home and grants (empty for now) from
  the given reader and returns a principal with a fresh `access.Set`. A missing
  account is `ErrUnauthorized`.

- [ ] Commit: `feat(service): reload account access inside transactions`

**Review questions**

1. `git grep -n 'Prefix' internal/service`: explain every remaining use.
2. Pick ten `allow` calls. Is the scope right, and is the path the one that is
   actually used afterwards?
3. Is there a method that returns data about objects without any check, relying on
   its caller?

---

## Stage 4.3: Personal files stay private (critical)

Read ACC 5.

### Task 4.3.1: `protect`

**Files:** `internal/service/protect.go`, all writers, `protect_test.go`

- [ ] Implement `protect` and call it before **every** `InsertObject` and
  `UpdateObject` in `internal/service`: create, upload (new and overwrite), patch,
  batch patch, move, move tree, restore, restore group, symlink insert and
  retarget, symlink tree, text edit. The parking step of `moveTree` with its
  placeholder path is the only exception; say so in a comment there.
- [ ] A test in `internal/archtest` or `protect_test.go` parses the package and
  fails if a function calls `InsertObject` or `UpdateObject` without calling
  `protect`, except the listed one.
- [ ] `explicit` as in the table of ACC 5.

**Tests:** the table of ACC 5, each row for an admin key, a key with a prefix inside
the space, and the account. Rule 1: files named `homes` and `projects`, by
create, upload, move, rename, restore, symlink; also `homes/<id>`. After every
test, one query proves that no object below the homes root is anything but
private.

- [ ] Commit: `feat(service): keep personal files private on every path`

### Task 4.3.2: Links

- [ ] `CreateLink`, `ResolveLink` as in ACC 5.

**Tests:** link to a personal file, to an outside symlink with a personal target;
a link made before the move into a space dies and lives again after moving back;
the answer equals that for an unknown link.

- [ ] Commit: `feat(service): no signed links to personal files`

**Review questions**

1. List all SQL statements that write `visibility`. Which code path leads to each?
2. Can an API key with `admin` make a personal file reachable for anonymous
   visitors by any sequence of operations, including directory policies,
   symlinks, trash, overwrites, and changes of settings?
3. Does a REST client see new errors in an installation without accounts?

---

## Stage 4.4: Sign-in through Vela Auth (critical)

Read AUTH 14 to 19.

### Task 4.4.1: Client

**Files:** `internal/oidcclient/` (new; may import only the standard library,
go-oidc, oauth2), `internal/config`, `internal/velad/serve.go`

**Produces:**

```go
var ErrUnavailable, ErrNotSignedIn, ErrRejected error

type Identity struct{ Subject, Username string }

func New(Config{Issuer, ClientID, ClientSecret, RedirectURL string; HTTP *http.Client}) *Client
func (c *Client) AuthURL(ctx, state, nonce, verifier string) (string, error)
func (c *Client) Exchange(ctx, code, verifier, nonce string) (Identity, token string, expires time.Time, err error)
func (c *Client) Check(ctx, token string) (Identity, error)
func (c *Client) Revoke(ctx, token string) error
func (c *Client) Lookup(ctx, username string) (Identity, error)
```

- [ ] Configuration and validation of AUTH 14. Lazy discovery behind a mutex; a
  failed attempt is repeated at the next call.
- [ ] `Exchange` does steps 5 to 7 of AUTH 16. `Check` makes its own request to the
  userinfo endpoint and classifies the status as in AUTH 17; the library's
  `UserInfo` hides it.
- [ ] `velad` starts while the issuer is down.

**Tests:** against a fake provider in the test that can lie: wrong `iss`, `aud`,
nonce, `azp`, `at_hash`, `alg` `none` and `HS256`, unknown key, expired, `sub` mismatch
between token and userinfo, redirects, 2 MiB body, timeout; status 200, 401, 403,
404, 500 for `Check`.

- [ ] Commit: `feat(oidc): client for Vela Auth`

### Task 4.4.2: Sign-in, callback, session

**Files:** `internal/server/{oidc.go,web.go,public.go}`,
`internal/service/accounts.go`, tests

- [ ] Routes of AUTH 15 and 16 in the given order; sessions of 17; the switch of
  modes in 14 with deletion at startup.
- [ ] `Server.session` in `oidc` mode: returns the principal, or marks the request
  as unavailable. `servePublic` answers 503 in one place, after routing and before
  the handler, for index, object, management, share, and shared pages.
- [ ] `UploadInput.BeforeCommit func(context.Context) error`, called once after the
  body was read, before `Update`; an error deletes the blob.
- [ ] The janitor task `web_sessions` also removes stale account sessions;
  `session revoke-all` deletes both kinds.

**Tests:** the whole flow in process with the real `vela-auth`; each failure of the
callback in order; cookie deleted afterwards; `next` with hostile values; landing
in the personal space; two tabs; old key cookie in `oidc` mode and the reverse;
each row of the table in 17; disable and revoke through the socket end access
with the next request, and during an upload; provider down: public file for a
visitor 200, any session page 503, REST with a key 200.

- [ ] Commits: `feat(web): sign in with Vela Auth`, `feat(web): check the account
  session on every request`

### Task 4.4.3: Signing out

- [ ] AUTH 18.

**Tests:** after signing out, "sign in" asks for the password; provider down → page
with its link and the local session is gone; cross-site post refused.

- [ ] Commit: `feat(web): sign out of both servers`

**Review questions**

1. Which checks of AUTH 16 would a careless reordering break? Verify the order in
   the code.
2. Is there any request on which a session is accepted without asking the
   provider?
3. What does a user see in each of these cases: provider slow (4 s), provider
   gives 502 from its proxy, wrong client secret after a rotation?
4. Can a visitor make `velad` write to its database without signing in?

---

## Stage 4.5: Views and navigation

Read ACC 6, MGT 6.

### Task 4.5.1: Listings and files

**Files:** `internal/service/webview.go`, tests

- [ ] `IndexFor` and `ResolvePublicFor` for accounts as in ACC 6.1, in separate
  functions. The functions for key sessions stay untouched.

**Tests:** own space empty and filled; hidden directories inside it are visible;
another account's space is byte-identical to a missing path (page, JSON,
redirect of a slashless path); public files outside; a symlink in the own space to
a private file elsewhere is not listed and is 404, to a public one works; the
homes root itself 404; expired objects.

- [ ] Commit: `feat(service): views for accounts`

### Task 4.5.2: Navigation and actions

**Files:** `internal/index/{page.go,theme/*.html}`, `internal/server/{public,manage}.go`

**Produces:** `index.Section{Label, URL string; Current bool}`, `Page.Sections`,
`ErrorPage.Sections`, `Page.Location string`, `Session.User string`.

- [ ] Sections, breadcrumbs, titles, footer of ACC 6.2; actions of ACC 6.3 from
  `access.Set`. Move the existing section links into `Sections` for key sessions
  (Files, Trash). "Shared" and "All files" exist from plan 05; do not render them
  yet.
- [ ] No visibility field and action in personal spaces; directory settings show
  title and description only, and the server refuses other fields.

**Tests:** complete page of an account against a fixture; breadcrumbs never contain
`homes` or the ID; the action table row by row; current section marked.

- [ ] Commit: `feat(web): navigation and actions for accounts`

### Task 4.5.3: Management for accounts

- [ ] Add `CreateSavedDirectory` to the account service allowlist with current
  write checks at the parent and target. Persist folders created by the
  directory form and record the creator account ID in the same transaction
  (ACC 3.1). Render saved empty folders in
  parent listings and at their normal URLs when the viewer has access. Carry
  saved folders through rename, move, trash and restore. Include empty-only
  groups in listing, pagination and retention. Apply write and namespace checks
  within the same transaction for file and directory mutations. Expose saved
  prefixes through the existing unfiltered, nonrecursive REST and CLI listing
  contract in SPEC. Implement the additive recursive move, delete and purge
  response fields in SPEC 10.4 and the CLI handling in SPEC 12. Keep individual
  file trash entries and group operations interoperable (ACC 8). Plan 05 adds
  grant editing for creators and administrators.

**Saved directory checks:** after removing the last file under an implicit
parent `a/`, a read-only viewer with access to both directories can navigate
from the root of the location through `a/` to the saved empty `a/b/`. Check
that a viewer without access to the saved child sees no row or breadcrumb
created by that child. List and open an empty folder after sign-out and
sign-in and after a restart; remove the last file; rename, move, trash and undo
an empty folder; reject repeat and concurrent duplicate directory creation
without changing its creator; reject concurrent file and directory creation at
the same path; verify that a different account cannot discover a private folder
by URL. Cover directory-only and mixed trash, a destination conflict with full
rollback, and directory-only retention without blob operations. Test listing
deduplication, cursor boundaries, object filters, recursive listing and prefix
scope. Exercise empty-only and mixed recursive REST and CLI operations, unchanged
object counts and trash IDs, group restore after individual file restoration,
and denial when an account can write the target but lacks write access at its
parent.

- [ ] All routes of plan 01 with an account principal. Where a method compares
  against a key's prefix, use the level. Trash lists groups of the own space.
  Moves between spaces stay refused with "not found" until plan 05: an account has
  no other space yet.

**Tests:** run the test tables of plan 01's stages 1.3 to 1.6 a second time with an
account as the user (make them parametric over the kind of session); 20 attempts
to reach another account's space through every field of every form.

- [ ] Commit: `feat(web): file management in personal spaces`

**Review questions**

1. Which texts, titles, URLs, JSON fields or headers show the homes root or an
   account ID to somebody else?
2. Is the anonymous view inside a signed-in account's session exactly the anonymous
   view, apart from the frame?

---

## Stage 4.6: Provisioning and tests

### Task 4.6.1: `velad user create` prepares the space

- [ ] ACC 9.1.

**Tests:** both steps succeed; second step fails → exit code 1 and credentials
printed; repeat → "already exists; personal space ready"; wrong issuer.

- [ ] Commit: `feat(velad): prepare the personal space of a new account`

### Task 4.6.2: Stand and browser tests

- [ ] `make dev-auth` and `make test-oidc` now start `velad` in `oidc` mode next to
  `vela-auth`. `test/oidc`: first sign-in to the own space, rename of the account,
  restart of each server, provider down and up again.
- [ ] `test/webui/account.spec.js`: first sign-in with setup (`@noscript`), upload by
  drag and drop into the own space, sign-out, other browser stays signed out.
- [ ] Commit: `test(oidc): accounts end to end`

### Task 4.6.3: Documentation

- [ ] `docs/web-auth.md`: modes; `docs/configuration.md`: new variables; new
  `docs/accounts.md`: model, private space, what administrators and API keys can
  see (**an administrator key reads personal files; say so plainly**), switching
  modes; `docs/architecture.md`; AGENTS.md: map, invariants (levels only in
  `internal/access`, `protect` before every write, provider asked on every
  request); `examples/nginx`: `location /_vela/auth/` with `error_log /dev/null`,
  because the callback's query contains the code; SPEC section 21; CHANGELOG.
- [ ] Commit: `docs(accounts): accounts and personal spaces`

**Stage checks:** the whole table of the README.

---

## Plan review

Beyond the README rules:

1. Work through ACC 11, items 1 to 8, each with evidence.
2. **Isolation test.** Two accounts and an anonymous visitor. Write a program that
   sends every route, method and field with values that point into the other
   account's space, and compares the answers with those for paths that do not
   exist. Report every difference, including timing above 50 ms.
3. **Compatibility.** Check out the tests of `master` over this branch's code. All of
   `internal/server`, `internal/service`, `client`, `internal/cli` pass in `key` mode.
4. **Migration.** Upgrade a copy of a realistic `v0.11.1` data directory; start in
   `key` mode, then `oidc`, then `key` again. Nothing is lost, no old session lives.
5. **Outage.** Stop and start `vela-auth` under load. No request is ever answered
   with somebody else's or with private content without a check.
