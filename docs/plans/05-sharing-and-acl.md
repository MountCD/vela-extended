# Plan 05: Sharing and access

**Goal:** shared spaces managed by the administrator, directories shared by users,
and correct behavior of every operation when rights differ from path to path.

**Branch:** `plan/05-sharing-and-acl`, from `master` after plan 04.

**Specifications:** [ACC](../specs/user-access.md) sections 6 to 11 and 4 again,
[AUTH](../specs/vela-auth.md) section 11.

**Architecture:** `internal/access` already understands grants. This plan stores
them, loads them on every request, and settles the operations that touch more
than one space.

## Global constraints

- Security critical throughout. **Stop** rather than improvise.
- Grants are read from the database for every request and again in every write
  transaction. No cache.
- Every refusal for lack of access looks like a missing path, except where ACC
  gives a text.
- Key sessions and REST stay as they are, apart from the rules ACC names "for all
  principals".

---

## Stage 5.1: Shared spaces and grants

Read ACC 2, 9.2.

### Task 5.1.1: Repositories

**Files:** `internal/store/migrations/0009_grants.sql`, `internal/store/grants.go`,
`internal/domain`, `internal/service/deps.go`

**Produces:** `domain.Grant{Prefix, AccountID string; Scope api.Scope; GrantedBy
string; CreatedAt, UpdatedAt time.Time}`; `GrantsByAccount`, `GrantsUnder(prefix)`,
`GrantsAt(prefix)`, `PutGrant`, `DeleteGrant`, `DeleteGrantsUnder(prefix) (int,
error)`, `MoveGrants(from, to string) (int, error)`, `DeleteSpace`.

- [ ] `MoveGrants` rewrites the prefix with string functions on the exact length of
  `from`, not with `replace()`: a directory can repeat its own name (`a/a/`).

**Tests:** `MoveGrants` for `a/` → `b/` with grants on `a/`, `a/a/`, `ab/`; `GrantsUnder`
does not match `projectsx/`; constraints.

- [ ] Commit: `feat(store): grants`

### Task 5.1.2: Load grants

- [ ] The session and `current` fill `access.Set.Grants`.

**Tests:** a revoked grant ends access with the next request, and for an upload in
progress before its commit.

- [ ] Commit: `feat(service): apply grants to account sessions`

### Task 5.1.3: Commands

**Files:** `internal/service/grants.go`, `internal/velad/users.go`, tests

- [ ] The commands of ACC 9.2, with service methods `CreateShare`, `ListShares`,
  `RemoveShare`, `AdminGrant`, `AdminRevoke`, `AccountGrants`. They take no principal:
  only `velad` calls them, like `CreateKey`.
- [ ] `grants NAME` prints a table: DIRECTORY, ACCESS, SOURCE ("administrator" or
  "shared by NAME").

**Tests:** complete outputs; overlap in both directions; the homes root; a file at
the path or a parent; adoption count; a grant inside, at, and outside a shared
space; root grant; admin grant and revoke on a saved personal directory,
including an empty one; refusal on an implicit personal directory; removal
deletes only the grants below; changes work while the server runs.

- [ ] Commits: `feat(service): shared spaces and administrative grants`,
  `feat(velad): share and grant commands`

**Review questions**

1. Can two spaces overlap through any order of commands, including the first claim
   of the homes root after shares exist?
2. Which command could give access to a personal space?

---

## Stage 5.2: Views with grants

Read ACC 4.3, 6, 10.2.

### Task 5.2.1: Shared and all files

- [ ] Sections "Shared" and "All files"; breadcrumbs per location; `..` ends at the
  location's root; the homes root is left out of the root listing.
- [ ] Page `/_vela/shared` (GET, account sessions only, also with web writes off),
  using `.table`; new template data `index.SharedPage`.
- [ ] Actions for mixed levels: a row's actions follow its own level and that of the
  page's directory.

**Tests:** the matrix below for index pages, files and `?format=json`; a stronger and
a weaker grant inside another; a root grant sees shared spaces and unassigned
files but no foreign home, not in counts, nor in "latest change" times either;
labels sort; empty state; symlinks from a readable directory to an unreadable
private file are not listed.

| Account | own space | `projects/` | `documents/` | everything |
| --- | --- | --- | --- | --- |
| alice | owner | rw | rw | |
| bob | owner | ro | rw | |
| charlie | owner | | ro | |
| dana | owner | | | root grant rw |
| erin | disabled | rw | | |
| frank | pending | | | |

This matrix is the fixture for all later stages. Put it into one helper used by
service, server and container tests.

- [ ] Commit: `feat(web): shared directories and full access`

**Review questions**

1. Compare what dana sees at the root with what an `admin` key sees. Is exactly the
   homes root missing, also in counts?
2. Where is the name of a parent directory of a shared directory visible to its
   recipient? Only the URL is allowed.

---

## Stage 5.3: Moving between spaces (critical)

Read ACC 7.

### Task 5.3.1: Rules

**Files:** `internal/service/{move,spaces}.go`, `errors.go`, tests

**Produces:** `ErrConfirmationRequired` with details `from`, `to`, `becomes_private
bool`, `lost_grants int`; `MoveOptions.CrossSpace bool`; `(*Service).spaceOf(ctx, r,
path) (domain.Space, bool, error)`.

- [ ] Order inside the transaction for each request: `current`; levels of source,
  parent of source, target; space roots inside the source; table of ACC 7.2;
  confirmation; grants at the target; conflicts; write; grants of the source.
- [ ] A batch asks for confirmation once and is refused as a whole.
- [ ] `internal/server/errors.go` maps `ErrConfirmationRequired` to `conflict`, only as
  a safety net; a test proves that REST never produces it.

**Tests:** the table of ACC 7.2 for a file, a directory, a selection, with account
and with key; the refusal text; parent rule: renaming or moving a granted
directory by its recipient, with `rw` on it; a grant `ro` deep inside a directory
that is moved with `rw` refuses the whole move; space root inside the source for
keys, too; visibility after each move.

- [ ] Commit: `feat(service): rules for moves between spaces`

### Task 5.3.2: Grants follow

- [ ] ACC 7.4 in the same transaction.

**Tests:** within a space; out of it (deleted, counted); target with leftover
grants refused; a conflict later in the batch restores the grants; move to an
ancestor (`a/b/` → `b/`); `a/` → `a2/`.

- [ ] Commit: `feat(service): carry grants with moved directories`

### Task 5.3.3: Confirmation page

- [ ] ACC 7.3 through the move handler. Drag and drop needs no script change; prove
  it.

**Tests:** each sentence appears exactly when its condition holds; `confirm`
without `go` does nothing; a grant revoked between question and confirmation; a
browser test for dragging from "My files" to a shared directory through a
breadcrumb.

- [ ] Commit: `feat(web): confirm moves between spaces`

**Review questions**

1. Take the role of a recipient with `rw`. Try to get a file out of the owner's space
   without leaving a trace: move, rename, trash and restore, symlink, batch,
   directory over directory, drag and drop.
2. Can moved files ever become readable for somebody whom the confirmation page did
   not announce?
3. Is the state of grants after a rollback identical to before? Dump and compare.

---

## Stage 5.4: Trash and batches

Read ACC 6.3, 8, MGT 4.10.

### Task 5.4.1: Trash with grants

- [ ] Apply ACC 8 checks to every saved directory member of a trash group, with
  the same transaction and current permission checks as object members. Test a
  mixed subtree containing an empty read-only child and verify rollback when
  authority changes or the destination now conflicts.

- [ ] Visibility, restore rules including the refusal for foreign personal spaces,
  Location column, paging after filtering.

**Tests:** the owner sees what a recipient trashed, the recipient too while the
grant lasts; after revocation neither list nor restore by ID nor undo; restoring
elsewhere in all combinations of spaces; a recipient restores to their own space →
refused; a group with one member below a stronger or weaker grant; 300 groups of
which 5 are visible.

- [ ] Commit: `feat(web): trash for shared directories`

### Task 5.4.2: Batches with mixed rights

**Tests:** for every batch operation, a selection whose last object is `ro`, or
personal, or of another space: nothing changes; the message names no path the
viewer cannot read; counts do not include unreadable objects.

- [ ] Fix what the tests show; expected are few changes.
- [ ] Commit: `test(service): batches across different rights`

### Task 5.4.3: Symlinks

**Tests:** symlinks between own, shared, foreign and unassigned directories: listing,
opening, metadata form, target path in any output, move of the link, move of the
target into and out of personal spaces, trash of the target.

- [ ] Commit: `test(service): symlinks across spaces`

**Review questions**

1. Which messages contain a path? For each: can the viewer read that path?
2. Is there a difference between "group does not exist" and "group you may not
   see"?

---

## Stage 5.5: Sharing by users

Read ACC 10.

### Task 5.5.1: Service and page

**Files:** `internal/service/grants.go`, `internal/server/manage_share.go`, theme,
tests

**Produces:** `ShareInfo(ctx, p, prefix)`, `SetGrant(ctx, p, prefix, accountID,
scope)`, `RemoveGrant(ctx, p, prefix, accountID)`, `ListShared(ctx, p)`.

- [ ] Routes `share` and `share/remove` in the action table; `Actions.Share`; menu
  entry "Share" after "Change visibility"; icon `shared` in `icons.go` in the style
  of the others, and the flag.
- [ ] Lookup through `oidcclient.Lookup`, then `EnsureAccount`, then `SetGrant` with the
  account ID. The limiter of ACC 10.1.
- [ ] Apply ACC 3.1 to saved directories, including empty ones. Use the grant
  resolver for live inheritance. Recheck the creator's write access in the
  grant transaction and allow administration through the existing grant commands.
- [ ] Show last-editor attribution and currently manageable grants in the shared
  page, including creator-managed grants outside the creator's own space
  (ACC 10.2). Keep existing attribution when a creator loses access. Offer
  removal of an exact direct grant on an absent directory only to the current
  owner of the containing personal space, under ACC 3.1 and 10.1.

**Tests:** share, change, remove; every message; the home itself, a virtual
directory, a file and an unauthorized foreign directory → not possible; a
recipient who did not create the folder sees no share action and gets 404 on
the route. Test creator and admin editing on an empty directory, a child
override, live parent grant changes, and creator access revoked before saving.
Verify the menu and mutation rules for personal-space owners, non-owner
creators, other writers and administrators. After removing a direct grant,
verify both inherited read and inherited write and the notice shown to the
editor. Trash a previously shared directory, remove its direct grant as the
personal-space owner, restore the directory and verify that the removed grant
does not reappear. Verify that another writer cannot remove that grant and the
owner cannot add or update grants while the directory is absent. Check grant
attribution and visibility after creator revocation and
account rename. Also test a different account taking the previous name,
31 lookups, provider downtime and escaping names.

- [ ] Commit: `feat(web): share directories with other accounts`

**Review questions**

1. Is a name used anywhere as a key after the lookup?
2. What can an owner learn about other accounts through this form?
3. What happens to a grant when the directory is trashed, restored, renamed,
   emptied, recreated? Compare with ACC 7.4 and with what the page tells the owner.

---

## Stage 5.6: Test stand and documentation

### Task 5.6.1: Stand

- [ ] `make dev-auth` creates the matrix of 5.2 on first start and prints the
  accounts with their passwords (generated; permanent ones set through the setup
  page by the script, frank stays pending). `make test-oidc` uses the same.
- [ ] `test/oidc/matrix_test.go`: for every account × location × operation (list,
  open, upload, rename, move out, trash, restore, share) the expected result from
  one table.
- [ ] `test/webui/sharing.spec.js`: two browser contexts; alice shares, bob opens,
  uploads, loses access while the page is open.
- [ ] Commit: `test(oidc): access matrix`

### Task 5.6.2: Documentation

- [ ] `docs/accounts.md`: shared spaces, grants, sharing, moves, trash, what a
  recipient can see and do, leftover grants; command reference. AGENTS.md:
  invariant for grants. ACC and AUTH status lines "accepted, implemented". SPEC
  section 21, CHANGELOG.
- [ ] Commit: `docs(accounts): sharing and grants`

**Stage checks:** the whole table of the README.

---

## Plan review

Beyond the README rules:

1. ACC 11 again, all items, with evidence, now with grants.
2. **Model test.** Write a program that keeps a simple model in memory (objects,
   spaces, grants), performs 20000 random operations by random accounts and keys
   through HTTP, and after each compares the visible tree of every account with
   the model. Keep it in the repository as a test with a short default run and a
   seed in its output.
3. **Revocation.** For every operation, revoke between the first check and the
   commit. Use the store decorator.
4. **Escalation.** List all operations that write to `grants` and `spaces`. For each:
   who can trigger it, directly or indirectly?
5. **Usability.** Go through the texts as a user who has never read the
   specification. Does each page say who will see the files?
