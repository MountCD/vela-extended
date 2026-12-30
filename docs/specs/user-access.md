# Accounts, personal spaces and sharing

Status: accepted, not implemented. Sections 1 to 6 and 9.1 are implemented by
[plan 04](../plans/04-accounts-and-personal-spaces.md), the rest by
[plan 05](../plans/05-sharing-and-acl.md). Short name in plans: **ACC**.

This document defines what a signed-in **account** may see and change in `velad`.
Who the account is, is decided by [vela-auth.md](vela-auth.md) (AUTH). Pages and
forms are those of [webui-management.md](webui-management.md) (MGT).

MUST, SHOULD and MAY have their usual meaning. Texts in quotation marks are part
of the contract.

## 1. Model

| Term | Meaning |
| --- | --- |
| Account | local record for one OIDC identity, the pair issuer and subject |
| Homes root | one top-level directory that holds all personal spaces, default `homes/` |
| Personal space | `homes/<account id>/`, owned by exactly one account |
| Shared space | a directory the administrator declared as shared, for example `projects/` |
| Grant | `ro` or `rw` for one account on one directory and everything below it |
| Saved directory | explicitly created directory that exists even without objects and records its creator when created by an account |
| Root grant | a grant on the empty prefix: the whole store **except** personal spaces |
| Location | what the interface calls a place: "My files", a shared directory, "All files" |

Levels, weakest first: `None`, `Read`, `Write`, `Owner`. A grant `ro` gives
`Read`, `rw` gives `Write`. `Owner` exists only inside one's own personal space.
There are no negative grants.

Accounts act only through the browser. API keys stay what they are: prefixes with
a scope, managed by `velad key`, unaffected by grants. Section 5 applies to them
too.

## 2. Storage

```sql
-- 0008_accounts.sql (plan 04)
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

-- 0009_grants.sql (plan 05)
CREATE TABLE grants (
    prefix     TEXT    NOT NULL CHECK (prefix = '' OR substr(prefix, -1) = '/'),
    account_id TEXT    NOT NULL REFERENCES accounts (id),
    scope      TEXT    NOT NULL CHECK (scope IN ('ro', 'rw')),
    granted_by TEXT    NOT NULL DEFAULT '', -- account ID of the last grant editor; '' for the administrator
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (prefix, account_id)
) STRICT;
CREATE INDEX grants_account ON grants (account_id);
```

The homes root is stored in `meta` under `homes_prefix` once it is claimed.
`trash.deleted_by_key` and `links.created_by_key` store `account:<id>` for accounts.

Names are not unique here, on purpose. After a rename two rows can show the same
name for a while. Code MUST NOT look up an account by `name`.

## 3. Creating an account

`VELA_HOMES_PREFIX` (default `homes/`) is one path segment plus `/`, valid for
`api.CleanPrefix`. It is only a wish until the first account exists.

`Service.EnsureAccount(ctx, issuer, subject, name) (domain.Account, error)` is
idempotent and runs in one transaction:

1. An account with this issuer and subject exists: store the name if it changed,
   return it.
2. Otherwise read `homes_prefix`. If it is unset, claim the configured prefix:
   there must be no object at or below it, no object at the path without the
   slash, no saved directory, trash member or directory policy at or below it,
   and no shared space that overlaps. Violation: `ErrConflict` "homes/ is already in use; set
   VELA_HOMES_PREFIX to an unused directory". Store it.
3. Insert the account with a new ULID and its personal space
   `<homes root><id>/`.

It is called by the OIDC callback, by `velad user create`, and wherever a username
was resolved through the lookup of AUTH section 11. A failure between the two
servers is therefore repaired by the next call; no cleanup is needed.

Once claimed, a different `VELA_HOMES_PREFIX` stops `velad serve` with "the homes
directory is already homes/; it cannot be changed".

### 3.1 Saved directories

An explicit creation persists the directory and its optional creator account ID
in the metadata database. It creates no grants. The new directory and its
descendants inherit the effective access of the parent through section 4.2.
Inheritance stays live when the parent's grants change. Explicit grants on the
directory take precedence for their recipients under the same rule. If a path
is reused, existing explicit grants at that path still apply under section 7.4.

Creating a directory requires write access at the parent and target. Creation and
path conflict checks run in the same transaction. Reject an existing directory,
including a saved empty one, and preserve its creator and grants. A file and a
saved directory cannot occupy the same path, and an ancestor of a saved
directory cannot be a file. Object writes use this same namespace check. A
saved directory remains present through navigation, sign-out, restart, and
removal of its last file. Rename, move, trash and restore carry the saved
directory with its descendants, including an empty directory. Cross-space move
and restore still follow the space access rules, including section 7 for grants.

Use one authorization rule for the Share action, the page and grant mutations.
Below a personal space root, its owner may manage grants on saved directories
and implicit directories with live objects. A saved directory's creator may
manage its grants while they have current write access there. Administrators
may manage grants on saved directories through section 9.2. The creator ID
confers no read or write access. Recheck current authority inside the grant
write transaction. Use the same rule for adding, changing and removing a
direct grant on a live directory. If a directory disappears or is trashed, the
current personal-space owner may still remove a direct grant at its original
prefix below their home. This removal-only action requires the exact existing
grant. It neither creates a directory nor changes inherited grants or grants
on other prefixes.

## 4. Access

### 4.1 Package

`internal/access` is pure: it imports only `api`, does no I/O and has no clock.

```go
type Level int // None, Read, Write, Owner

type Grant struct {
	Prefix string
	Level  Level // Read or Write
}

// Set is everything needed to decide access for one account.
type Set struct {
	HomesRoot string // "homes/"
	Home      string // "homes/<id>/"
	Grants    []Grant
}

func (s Set) Level(path string) Level
func (s Set) Locate(path string) (Location, bool)
```

### 4.2 Resolving a level (critical)

`path` is a clean object path, or a prefix that is empty or ends in `/`.

```text
Level(path):
    if path is within Home:                       return Owner
    if path equals HomesRoot:                     return None
    if path is within HomesRoot:
        space := HomesRoot + first segment of the rest + "/"
        candidates := grants whose Prefix is within space
    else:
        candidates := all grants
    best := the candidate with the longest Prefix such that path is within Prefix
    if there is none:                             return None
    return best.Level
```

"Within" is `api.IsWithin`. The longest prefix wins even if it is weaker: `ro` on
`projects/legal/` limits `rw` on `projects/`. A root grant never reaches into
personal spaces, because grants from outside a personal space are not candidates
there.

Test vectors; the implementation MUST pass all of them:

| Set | Path | Level |
| --- | --- | --- |
| home `homes/b/`; `projects/` ro; `projects/api/` rw; `homes/a/Photos/` ro | `homes/b/` | Owner |
| | `homes/b/x/y.txt` | Owner |
| | `homes/bb/x.txt` | None |
| | `homes/` | None |
| | `homes/a/` | None |
| | `homes/a/Photos/` | Read |
| | `homes/a/Photos/1.jpg` | Read |
| | `homes/a/Photos2/1.jpg` | None |
| | `homes/a/Photos` | None |
| | `projects/` | Read |
| | `projects/x.txt` | Read |
| | `projects/api/` | Write |
| | `projects/api/v1/x` | Write |
| | `projects/apix` | Read |
| | `projectsx/a` | None |
| | empty | None |
| home `homes/c/`; empty prefix rw; `legal/` ro; `homes/a/Photos/` rw | empty | Write |
| | `x.txt` | Write |
| | `legal/x.txt` | Read |
| | `homes/` | None |
| | `homes/a/x.txt` | None |
| | `homes/a/Photos/x.jpg` | Write |
| | `homes/c/x.txt` | Owner |
| | `homesick/x.txt` | Write |
| home `homes/d/`; no grants | `homes/d/` | Owner |
| | `x.txt` | None |

### 4.3 Locations

`Locate(path)` returns the place under which the interface shows a path:

1. within `Home`: kind `home`, prefix `Home`, label "My files";
2. else the candidate grant (as in 4.2, without the root grant) with the
   **shortest** prefix that contains the path: kind `shared`, label the last
   segment of the prefix;
3. else a root grant, when `Level(path) > None`: kind `all`, prefix empty, label
   "All files";
4. else none.

### 4.4 Principal

```go
type Principal struct {
	KeyID, Name string
	Scope       api.Scope
	Prefix      string
	Web         bool
	Account     *AccountAuthority // nil for API keys and key sessions
}

type AccountAuthority struct {
	ID, Name string
	Access   access.Set
}
```

`checkPath(path)` is **removed** and replaced by

```go
func (p Principal) allow(need api.Scope, path string) error
```

so that every place that checks a path stops compiling until somebody has
decided which right it needs. For keys it is `require(need)` followed by the
prefix check, with unchanged errors. For accounts: `admin` is never satisfied;
`ro` needs `Read`, `rw` needs `Write`; level `None` gives `ErrNotFound` "not
found", a level that is too low gives `ErrForbidden` "this directory is read
only for you".

Further helpers:

| Helper | Meaning |
| --- | --- |
| `canRead(path) bool` | replaces direct prefix comparisons for symlink targets and DTOs |
| `keyOnly() error` | `ErrForbidden` for accounts; first line of every method marked "keys only" below |
| `actor() string` | key ID, or `account:<id>` |

For accounts `Scope` is `rw` when web writes are on, else `ro`; `Prefix` is empty
and MUST NOT be read. `current` (MGT section 2.3) reloads the account's spaces
and grants from the transaction for accounts.

| Service method | Accounts | Checks |
| --- | --- | --- |
| `IndexFor`, `ResolvePublicFor` | yes | section 6 |
| `Stat`, `ShowDir` | yes | `Read` |
| `Upload` | yes | `Write` on the path |
| `CreateSavedDirectory` | yes | current `Write` on parent and target, and namespace checks in the same transaction (section 3.1) |
| `PatchObject`, `PatchBatch`, `PatchDir` | yes | `Write` on every object; `PatchDir` also on the prefix |
| `CountSelection` | yes | `Read` |
| `MoveBatch` | yes | section 7 |
| `TrashBatch`, `ListTrashGroups`, `RestoreGroup` | yes | sections 7.4, 8 |
| `ShareInfo`, `SetGrant`, `RemoveGrant`, `ListShared` | accounts only | section 10 |
| everything else, including `List`, `ListTrash`, `Create`, `Download`, `EditText`, links, symlink creation, purge, `Delete`, `Restore`, `Move`, `PutDir`, `DeleteDir` | keys only | `keyOnly()` |

## 5. Personal files are always private

`personal(path)` is true when the homes root is claimed and `path` lies within
it. The rules hold for **every** principal, API keys with full access included,
and are enforced in one function that every write passes:

```go
// protect applies the rules of a path that is about to be written.
// It runs inside the write transaction, after the final path is known.
func (s *Service) protect(ctx context.Context, w Writer, o *domain.Object, explicit *api.Visibility) error
```

1. **No file may block a space.** If `o.Path + "/"` is a prefix of, or equal to,
   the homes root or any space prefix, fail with `ErrPathConflict` "PATH is
   reserved for a directory". Without this a file named `homes` or `projects`
   could lock out everybody while the directory is empty.
2. If `personal(o.Path)`: an `explicit` visibility other than `private` fails with
   `ErrForbidden` "files in personal spaces are always private"; otherwise set
   `o.Visibility = private`.

| Operation | `explicit` | Result inside a personal space |
| --- | --- | --- |
| create, upload with a visibility | the requested one | refused unless `private` |
| create, upload without one | nil | private, whatever `VELA_DEFAULT_VISIBILITY` says |
| overwrite | the requested one, if any | private |
| patch, batch patch of visibility | the requested one | refused unless `private`; a batch fails as a whole |
| patch of other fields | nil | stays private |
| move or rename into it | nil | becomes private |
| restore into it | nil | becomes private |
| symlink created with explicit visibility | the requested one | refused unless `private` |
| symlink with copied metadata, retarget | nil | private |

Moving out never changes visibility: the file stays private until somebody
publishes it.

Signed links: `CreateLink` fails with `ErrForbidden` "files in personal spaces
cannot be shared by link" when the object or its symlink target is personal.
`ResolveLink` answers `ErrNotFound` in the same cases, so a link made before a
move stops working. It works again if the file is moved back; that is documented,
not prevented.

A symlink outside that points into a personal space needs no rule: its effective
visibility is the stricter of the two, hence private.

Apart from rule 1, existing API behavior outside the homes root does not change
in any way.

## 6. What an account sees

### 6.1 Pages

- **`Level(prefix) >= Read`:** the full listing of the directory: every live
  object whatever its visibility, ignoring directory policies, as in a key session
  inside its prefix. Exceptions: the homes root is left out when listing the empty
  prefix, and symlinks are shown only if their target is readable for the account
  or effectively not private.
- **`Level(prefix) = None`:** exactly the anonymous page, status codes included.
  There are no "entrances" as for key sessions; navigation leads through
  locations.
- A readable saved directory renders and appears in its readable parent even
  when empty. A readable implicit directory also renders and appears in its
  readable parent when a chain of readable directories leads to a saved
  directory below it, even if that chain contains no live objects. Resolve
  access at each prefix using the existing account or key rules. A saved
  descendant alone grants no access to its ancestors and does not add entries
  to the anonymous index. Location roots can still render empty. An absent
  directory returns `404` or opens as a writable virtual directory
  (MGT section 4.1).
- Files: served when `Level(path) >= Read` and a symlink's target may be followed;
  otherwise the anonymous rules decide.
- Directory rows of a location carry the flag `shared` (icon, tooltip "Shared with
  N people") when the viewer owns them and a grant exists on exactly this prefix.
- The `..` row appears only below the root of a location, never at it.
- `/` is the ordinary public index.

### 6.2 Navigation

| Section | Target | Shown |
| --- | --- | --- |
| My files | `/<Home>` | always |
| Shared | `/_vela/shared` | always |
| All files | `/_vela/directory?path=` | only with a root grant |
| Trash | `/_vela/trash` | only when writing is on |
| Account | `<issuer>/account` | always |

These are the five sections webui-design allows at most. Breadcrumbs start at the
location, not at the site root: `My files / Documents`, `Shared / Photos / 2026`.
Segments above a shared directory are never shown as breadcrumbs. They do appear
in the URL; section 10 tells the owner so. The title of a location root is its
label. The footer says "signed in: NAME".

### 6.3 Actions

Fill `Actions` (MGT section 6) from levels. `parent` is `api.ParentPrefix(path)`:

| Action | Condition |
| --- | --- |
| `Open`, `Download` | `Read` |
| `EditMetadata`, `Upload`, `NewDirectory`, `Select`, `Drop` | `Write` |
| `EditVisibility` | `Write` and not personal |
| `EditDirectory` | `Write`; in a personal space the form shows only title and description, other fields are refused |
| `Rename`, `Move`, `Trash` | `Write` on the path **and** on `parent` |
| `Share` | account can manage grants on the directory under section 3.1 |

Removing or renaming an entry changes its parent directory, as on every file
system. This single rule protects the root of everything that was shared with
somebody: they have no rights on its parent.

Uploads in a personal space show no visibility field. In a shared space the
default for accounts is `private`, independent of `VELA_DEFAULT_VISIBILITY`.

## 7. Moving

### 7.1 Which space

`spaceOf(path)`: the personal space containing it, else the shared space, else
"unassigned" (reachable only by keys and root grants).

### 7.2 Rules

For every moved object or saved directory: `Write` on source and target path,
and `Write` on the parent of each selected source entry. In addition, for all principals: a move
whose source prefix contains or equals the prefix of a space fails with
`ErrConflict` "PATH is a shared space; remove the share first" (for personal
spaces: "PATH is a personal space").

| From → to | Accounts | Keys |
| --- | --- | --- |
| within one space | allowed | allowed |
| own personal space → shared or unassigned | with confirmation | allowed |
| shared or unassigned → own personal space | with confirmation | allowed |
| shared → other shared, or unassigned | with confirmation | allowed |
| **somebody else's** personal space → anywhere outside it | **refused** | allowed |
| anywhere → somebody else's personal space (needs `rw` there) | with confirmation | allowed |

The refusal is deliberate: a recipient may change and delete files in a shared
folder, and the owner finds deleted ones in the trash. Moving them away would
leave no trace. Text: "Only the owner can move files out of this space. Download
a copy instead."

### 7.3 Confirmation

Without `MoveOptions.CrossSpace` such a move fails with the new error kind
`ErrConfirmationRequired`, which never reaches the REST API because keys are not
asked. The move handler then renders a confirmation page with status `200`:

- title "Move to another space?", the entries, "From LOCATION", "To LOCATION";
- "People with access to LOCATION will be able to open these files." when the
  target is shared or somebody else's space;
- "All files become private." when the target is personal and some file is not;
- "Sharing with N people ends for the moved directories." when grants are lost;
- button "Move", link "Cancel", hidden `confirm=cross-space` plus the original
  fields. `confirm` is honored only together with `go=1`.

Drag and drop needs nothing special: it submits the same form.

### 7.4 Grants follow directories

Runs in the move transaction, for all principals:

| Case | Grants at or below the source prefix |
| --- | --- |
| target in the same space | rewritten to the new prefix |
| target in another space | deleted |

A move never merges sharing: if any grant exists at or below the **target**
prefix before the move, fail with `ErrConflict` "PATH already has sharing
settings; remove them first". Otherwise leftover grants of a directory that no
longer has files would silently apply to the moved ones.

Files carry no grants. Trashing and restoring do not touch grants: a directory
that gets files again under the same path is shared again, and the owner sees the
`shared` flag and the list in section 10.2.

## 8. Trash

A group is visible to an account when `Level(original path) >= Write` for every
remaining member, computed from **current** grants. Restore needs the same, plus
`Write` on every target path. Restoring to another space follows section 5 but
needs no confirmation, because the target is typed deliberately.

Store saved directories and their trash members in separate metadata tables in
the plan 04 account migration. Each saved directory has a stable ID, a unique
prefix and an optional creator account ID. A directory trash member retains
that ID, the original prefix, the creator, and the group's identity, deletion
time, actor, base and kind. It has no blob. Leave existing file and symlink
trash rows readable as before.

List and paginate groups across both member types, including directory-only
groups. A group count includes both member types. When trashing a subtree,
check current write access on every selected directory and its parent, and
check every affected member, including saved
empty descendants. Trash and restore mutate all group members in one
transaction. Group operations include only remaining members when a file or
symlink was individually restored or purged through the API. Restore validates
the source and destination paths and the
destination parent of each saved directory against current permissions,
rechecks space and namespace rules, and recreates each saved directory with its
original identity and creator. Any conflict or denied member rolls back the
whole operation. Purge and retention remove saved-directory trash members
without touching blob storage. The object-based REST trash contract and the
outcome of recursive REST operations are defined in SPEC section 10.4.

The refusal of section 7.2 applies to restores as well: an entry that was trashed
in **somebody else's** personal space can be restored only inside that space,
with the same message. Otherwise "trash, then restore to my files" would be a
way around the rule.

The Location column shows the location and the path below it, for example `My
files / Documents`. Members deleted by the janitor appear like any other.

The page loads groups in pages of 100 after filtering: fetch further pages from
the store until 100 visible groups are collected or none are left.

## 9. Administration

All commands run in the `velad` container with its data directory and
`VELA_AUTH_SOCKET`. `NAME` is resolved through the socket (`info`), then
`EnsureAccount`; an unknown name fails with `no account named "bob"`. The issuer
comes from the socket's answer; if `VELA_OIDC_ISSUER` is set and differs, the
command fails with "VELA_OIDC_ISSUER does not match the Vela Auth server".

### 9.1 Accounts

`velad user create NAME` creates the account in Vela Auth, then calls
`EnsureAccount`.

- If the second step fails, the command still prints the credentials, then exits
  with status 1 and "the personal space was not prepared: REASON; run the same
  command again".
- If the account already exists, it only prepares the space, prints "Account
  alice already exists; personal space ready." and exits with 0. It never resets a
  password.

### 9.2 Shared spaces and grants

| Command | Effect |
| --- | --- |
| `velad user share create PREFIX/` | declare a shared space |
| `velad user share list` | prefix, number of files, number of grants |
| `velad user share remove PREFIX/` | remove the space and all grants in it; files stay |
| `velad user grant NAME PREFIX/ --scope ro\|rw` | create or change a grant; `/` is the root grant |
| `velad user revoke NAME PREFIX/` | remove exactly this grant |
| `velad user grants NAME` | all grants of an account with their source |

- `share create`: the prefix is not empty, does not overlap another space or the
  homes root in either direction, and no file exists at the path itself or at one
  of its parents. Existing files are adopted unchanged: "Shared space projects/
  created. It contains 12 existing files; their visibility is unchanged."
- `grant`: the prefix must be `/`, a shared space, a directory inside one, or a
  saved directory. For other personal directories use section 10.1.
- All commands take effect with the next request; the running server reads grants
  from the database every time.
- There is no command to delete an account. `velad user disable` stops all access
  and keeps the files.

## 10. Sharing by users

### 10.1 Share page

`GET /_vela/share?path=PREFIX`, `POST /_vela/share`, `POST /_vela/share/remove`,
through the pipeline of MGT section 3. Apply the authorization rule of section
3.1. A saved directory can be shared even when empty. Return `404` when an account
is unauthorized to manage the named directory's grants. The remove route also
accepts the personal-space owner's removal-only action for an absent
directory, after rechecking ownership and the exact direct grant in the
transaction. Opening or editing sharing settings on that absent directory
still returns `404`.

```text
Share Documents

Username        [ bob            ]
Access          ( ) Can view   ( ) Can edit
                [Share]

People with access
bob             Can view     Change     Remove
charlie         Can edit     Change     Remove
```

- The username is resolved through AUTH section 11. Unknown or disabled: field
  error "There is no account with this name." Own name: "This is your own
  account." Provider down: `503` as in AUTH section 17.
- An existing grant for the account on this prefix is updated. Record the
  account that made the change, or the administrator marker for a command.
  Inherited grants are managed at the prefix where they are defined.
- Hint under the form: "They can open everything in this directory, now and
  later, and see its full path."
- 30 lookups per account and hour, in memory; then `429` "Too many attempts. Try
  again later." This keeps the form from listing all usernames.
- Notices: `shared` "Shared with NAME.", `unshared` "Removed the direct grant for
  NAME." Removing a direct grant can restore inherited read or write access.
  The name comes from the account record.
- A grant alone does not authorize further sharing. A recipient who creates a
  saved directory can manage grants on that directory under section 3.1.

### 10.2 Shared page

`GET /_vela/shared`, two lists:

1. **Shared with me:** the locations of kind `shared`, sorted by label. Columns:
   Name, From (the last grant editor's current account name, or "Administrator"),
   Access ("Can view", "Can edit").
2. **Shared by me:** direct grants the viewer can currently manage under section
   3.1, including creator-managed folders outside their personal space and
   remaining grants on paths in their own space whose folder is now empty or
   trashed. Show Directory, Person and Access. Show "Change" where the target
   can be edited and a "Remove" action for the owner on an absent directory.
   An account that loses management authority no longer sees
   those grants here. Its previous edits and their attribution are retained.
   Administrators use the grant commands of section 9.2.

Empty: "Nothing is shared with you yet."

## 11. Security summary

Each line is checked in reviews with a file and line as evidence:

1. No code path outside `internal/access` compares prefixes to decide access for
   accounts.
2. Every service method either calls `keyOnly()` or `allow` for every path it
   touches, before the transaction and again inside it with `current`.
3. No write bypasses `protect`: find every `InsertObject` and `UpdateObject`.
4. A path without access answers like a missing path, in pages, JSON, forms,
   symlink targets, trash, conflicts and counts.
5. Conflict messages name only paths the viewer can write to.
6. Grants, spaces and the session are read from the database on every request.
7. Revoking, disabling and signing out end access with the next request, and in
   the middle of an upload before the commit.
8. Names are never used to find an account in `vela.db`.
