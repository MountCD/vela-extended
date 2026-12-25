# Plan 01: File management

**Goal:** a signed-in browser session with an `rw` or `admin` key can manage files
and directories completely, without scripts, behind `VELA_WEB_WRITE`.

**Branch:** `plan/01-file-management`, from `master` after plan 00.

**Specifications:** [MGT](../specs/webui-management.md) (complete),
[webui-design](../specs/webui-design.md) (complete).

**Architecture:** the service already has transactional batches; this plan makes
them safe for long-lived web requests. The single handler file is replaced by an
action table with one pipeline and small handlers per topic. Templates get
ready-made permissions, so that plans 04 and 05 only change who fills them.

## Global constraints

- Off by default. With the switch off, anonymous and signed-in pages are
  byte-identical to `master` except for the stylesheet hash.
- REST, client and CLI behavior and messages do not change.
- No page of this plan loads a script. The three existing modules stay as files;
  plan 02 rewrites them.
- No new dependency, no CSP change.
- Handlers never decide access and never use `http.Error`.

## What exists after plan 00

| Code | State |
| --- | --- |
| `service.TrashBatch`, `RestoreGroup`, `PatchBatch`, `MoveBatch`, migration 0007 | usable, transactional; see defects |
| `service.ResolveWebPrincipal` | usable |
| `internal/server/manage.go` (one function per method, 460 lines) | replaced in stage 1.1 |
| `index.ManagePage`, `manage.html`, menus, styles | reworked in stage 1.2 |
| `selection.js`, `drag-drop.js`, `upload.js` | unloaded in stage 1.2 |

Known defects. Each is fixed by the named task, which must contain a test for it:

| # | Defect | Task |
| --- | --- | --- |
| D1 | A key revoked during a long upload still commits the file | 1.1.1 |
| D2 | Rename and visibility of one file can hit a different file that took its place | 1.1.2 |
| D3 | The trash page loads every group at once | 1.1.3 |
| D4 | Failures are plain text pages; 256 KiB limit breaks large selections with "Invalid form" | 1.1.4 |
| D5 | Every failure shows the same sentence | 1.1.5 |
| D6 | A failed form loses what the user typed | 1.2.2 |
| D7 | A broken custom theme is noticed only at the first write | 1.2.4 |
| D8 | An oversized file is read to its end before it is refused | 1.3.3 |
| D9 | The reference nginx configuration refuses every web upload over 1 KiB | 1.3.4 |
| D10 | Editing any field of an object whose expiry has passed fails | 1.5.1 |
| D11 | A bulk edit cannot clear an expiry | 1.6.2 |
| D12 | Changing a directory's visibility does not say how many files it affects | 1.5.2 |

---

## Stage 1.1: Authority and request pipeline (critical)

Read MGT 2, 3, 5.3, 7. No template changes in this stage.

### Task 1.1.1: Check authority inside the transaction

**Files:** modify `internal/service/{principal,web,objects,move,batch,batch_patch,dirs,trash}.go`;
create `internal/service/web_authority_test.go`

**Produces:** `Principal.Web bool`; `(*Service).current(ctx, r Reader, p
Principal) (Principal, error)` as in MGT 2.3.

- [ ] `ResolveWebPrincipal` sets `Web`; `WebSession` does not, and keeps scope `ro`.
- [ ] Call `current` as the first statement inside the `Update` closure of
  `Upload`, `Patch`, `PatchBatch`, `moveRequests`, `writeDir`, `TrashBatch`,
  `RestoreGroup`, and use its result for everything after it in the closure. Then
  repeat `require(ScopeRW)` and the path checks the function already does before
  the transaction (`dirWritePrefix` for `writeDir`).
- [ ] In `Upload`, a refusal inside the transaction must delete the new blob; the
  existing error path does that, do not bypass it.

**Tests:** table `TestWebAuthorityIsRechecked`, one row per function above, three
cases each: key revoked, scope reduced to `ro`, prefix changed so that the path is
outside. Change the key between the first check and the transaction by wrapping
the store with `service.DecorateStore` and acting in its `Update` before calling
the real one. Expect `ErrUnauthorized`, `ErrForbidden`, `ErrForbidden`, no change
in the database, and for `Upload` no additional blob file. A second table proves
that a principal without `Web` still succeeds in all these cases.

- [ ] Commit: `fix(service): recheck web session authority inside write transactions`

### Task 1.1.2: Preconditions with identity

**Files:** modify `internal/service/{objects,move}.go`, their tests

**Produces:**

```go
// Precondition names the object version an edit was based on. Zero fields are
// not checked.
type Precondition struct {
	ID       string
	Revision int64
}

type MoveOptions struct{ Expect Precondition }

func (s *Service) PatchObject(ctx context.Context, p Principal, path string, patch api.ObjectPatch, expect Precondition) (api.Object, error)
func (s *Service) MoveBatch(ctx context.Context, p Principal, requests []api.MoveRequest, opts MoveOptions) (api.MoveResponse, error)
```

- [ ] `Patch` becomes a call of `PatchObject` with only the revision. Error text and
  `current_revision` detail stay as they are.
- [ ] An ID mismatch is `ErrPreconditionFailed` "the object at PATH was replaced".
- [ ] `MoveOptions.Expect` with more than one request or a recursive one is
  `ErrInvalidRequest`.

**Tests:** `TestPatchObjectRefusesReplacedFile`: upload, remember ID and
revision 1, delete, upload again (revision is 1 again), patch with the old values
→ `ErrPreconditionFailed`, file unchanged. The same for `MoveBatch`.

- [ ] Commit: `feat(service): preconditions with object identity`

### Task 1.1.3: Selection count and paged trash groups

**Files:** modify `internal/service/{batch,deps}.go`,
`internal/store/trash.go`, `internal/domain/domain.go`, tests

**Produces:** `CountSelection(ctx, p, paths) (int, error)`;
`ListTrashGroups(ctx, p, before int64, limit int) (groups []TrashGroup, next
int64, err error)`; `domain.TrashGroup.Seq int64` (the group's `max(seq)`).

- [ ] `CountSelection` shares `selection` with the batches: give `selection` a
  `Reader` parameter instead of a `Writer`.
- [ ] Store: `HAVING … AND max(seq) < ?` when `before > 0`, `LIMIT ?`; the service
  asks for `limit+1` to compute `next`. `limit` 1 to 1000.

**Tests:** 250 groups page through completely without duplicates and in order;
groups created while paging do not shift pages; a prefix key sees only complete
groups; counts for a file, a directory, a mixed selection, a missing path.

- [ ] Commit: `feat(service): count selections and page trash groups`

### Task 1.1.4: The pipeline

**Files:** rewrite `internal/server/manage.go`; create
`manage_entries.go`, `manage_dirs.go`, `manage_upload.go`, `manage_trash.go`,
`manage_pipeline_test.go` in `internal/server`

**Produces:**

```go
// manageAction describes one route below /_vela/.
type manageAction struct {
	title string
	limit int64 // form body limit; 0 means the handler reads the body itself
	get   func(*Server, *manageRequest)
	post  func(*Server, *manageRequest)
}

type manageRequest struct {
	w    http.ResponseWriter
	r    *http.Request
	p    service.Principal
	view *index.Session
	form url.Values // query for GET, body for POST
}

var manageActions map[string]manageAction
func (s *Server) manage(w http.ResponseWriter, r *http.Request, name string, a manageAction)
func (s *Server) redirectResult(m *manageRequest, directory, result string, n int, undo string)
```

- [ ] First commit only moves code: split the current handlers into the files,
  behind the table, without changing behavior. `TestWebManagement` stays green.
  Commit: `refactor(server): split web management by topic`
- [ ] Then implement MGT 3 literally in `manage`, in the order of its table. Every
  failure uses `publicError` with the title and text from the table.
- [ ] Route names in the access log as in MGT 3. `HEAD` handled as `GET`.
- [ ] The upload route runs steps 1 to 4 here and does 5 and 6 itself.
- [ ] `redirectResult` is the only place that builds a management redirect.

**Tests:** `TestManagePipeline`, a table over all routes of MGT 4 with these rows:
switch off; no cookie; `ro` key; wrong method (check `Allow`); `POST` with
`Sec-Fetch-Site: cross-site`, with a foreign `Origin`, with neither header;
missing, wrong and foreign-session CSRF token; body one byte over the limit;
malformed encoding. Check status, title, `Cache-Control`, `Vary`, CSP and that
nothing changed. `TestManageOrder`: a cross-site request with an oversized body
gets `403`, not `413`. `TestManageLargeSelection`: 1000 paths of 1000 bytes are
accepted. `TestManageLogs`: the log contains neither a path, a token nor a query.

- [ ] Commit: `feat(server): one request pipeline for web management`

### Task 1.1.5: One mapping for service errors

**Files:** create `internal/server/manage_errors.go` and its test

**Produces:** `func (s *Server) formError(err error) (status int, text string,
page bool)`; `page` is true when a themed page replaces the form (404, 401, 500).

- [ ] Implement the table of MGT 5.3. An error that is not a `*service.Error` is
  logged with the request ID and becomes 500.

**Tests:** one row per table line, checking the exact text, including one path and
several paths in `details`, and an unknown error whose text must not appear.

- [ ] Commit: `feat(server): precise messages for failed web edits`

**Stage checks:** `make test`, `make lint`.

**Review questions**

1. For each function in 1.1.1: what happens if the key is revoked one instruction
   before `Update`, and one after `COMMIT`?
2. Is there a management path on which CSRF is not checked, or is checked after
   something was read or changed?
3. Can a response tell a path outside the prefix from a missing one? Compare
   status, body and headers byte by byte for every route.
4. Did a REST error message or code change? Compare with `master`.

---

## Stage 1.2: Page model and components

Read MGT 5, 6, 9 and the whole design document.

### Task 1.2.1: Actions replace `Writable`

**Files:** `internal/index/page.go`, `internal/index/theme/index.html`,
`internal/server/{manage,public}.go`, tests

**Produces:** `index.Actions` as in MGT 6; `Page.Can`, `Dir.Can`, `File.Can`;
`BuildPage` takes a new last parameter `can func(path string) Actions` (nil for
anonymous pages).

- [ ] The server passes a function that fills the actions for key sessions: all
  true for paths within the prefix with scope `rw` or `admin`, except: `Share`
  false; `EditDirectory` for the root only with `admin` and an empty prefix;
  `Rename`, `Move`, `Trash` false for the root and for a path that equals the
  key's prefix (its row can appear on a parent page).
- [ ] Remove `Writable` everywhere. Replace the two copies of the row menu with one
  template `entry-menu` that shows only allowed actions in the order of the
  design document: Download, Rename, Move, Edit metadata or Directory settings,
  Change visibility, hairline, Move to trash. No menu without any action.
- [ ] Remove the `<script>` element. Keep the files.

**Tests:** extend `manage_test.go` in `internal/index`: rows inside and outside
the prefix, root, `ro`; no script element; the menu order. The golden tests stay
green.

- [ ] Commit: `refactor(index): render web actions from explicit permissions`

### Task 1.2.2: Form model

**Files:** `internal/index/manage.go`, `theme/manage.html`,
`internal/server/manage*.go`, tests

**Produces:**

```go
type Field struct {
	Name, Label, Type, Value string // text, textarea, select, radio, checkbox, file, datetime-local, hidden
	Options                  []Option
	Hint, Error              string
	Required, Autofocus      bool
	MaxLength                int
}
type Option struct{ Value, Label, Hint string }

type ManagePage struct {
	Page
	Action string       // route below /_vela/
	Submit string       // label of the primary button
	Cancel string       // local URL
	Error  string       // form-level message
	Info   []string     // facts above the button, for example an affected count
	Entries []string    // selected paths, shown and sent as "selected"
	Target  string      // single path, sent as "path"
	Fields  []Field
	Picker  *Picker     // stage 1.4
	Trash   *TrashView  // stage 1.6
	Results []UploadRow // stage 1.3
}
```

- [ ] `manage.html` renders every field type with label above, hint below, error
  instead of the hint with `aria-describedby`, `autofocus` on the first invalid
  field. Radio groups use `fieldset` and `legend`. More than 10 entries: show the
  first 10 and "and N more".
- [ ] A helper in the server builds fields and applies submitted values over
  initial ones (MGT 5.2). All forms of later stages use it.
- [ ] Convert the existing forms.

**Tests:** each type renders once; submitted values survive for text, select,
radio, checkbox and textarea; values with quotes and `<script>` are escaped; error
and hint are linked.

- [ ] Commit: `feat(index): form model with hints, errors and kept values`

### Task 1.2.3: Components and styles

**Files:** `theme/assets/style.css`, `docs/specs/webui-design.md`, fixtures

- [ ] Add the reserved tokens `--danger`, `--warning`, `--success` with the values
  of the design document, and `.button-danger`, `.button-text`, notice variants
  `.notice-error` and `.notice-success` with an icon and text.
- [ ] Check every implemented component against sections 3, 5 and 7: target size
  24 px and 40 px for coarse pointers, focus outline, stacked tables below 640 px,
  no color literal outside `:root`, spacing steps, fields in `.login` use
  `--border-strong` now.
- [ ] Update the document: remove "reserved" where implemented, move the entries to
  section 4, update sections 5 and 11, state in the introduction that write
  controls exist when enabled.
- [ ] Regenerate the hash in the fixtures.
- [ ] Commits: `feat(index): complete management components`,
  `docs(webui): record implemented components`

### Task 1.2.4: Themes fail at startup, not at the first write

**Files:** `internal/index/index.go`, `docs/theme.md`, `index_test.go`

- [ ] `Load` additionally renders a writable page, the same page in selection
  mode, and a `ManagePage` with one field of every type and an error.
- [ ] Document `Can`, `ManagePage` and `manage.html` in theme.md, and that the
  package comment lists `manage.html`.

**Tests:** a custom `manage.html` with a misspelled field makes `Load` fail; a
custom theme without `manage.html` works; a custom `index.html` from `v0.11.1`
still loads and shows no write controls.

- [ ] Commits: `fix(index): check management templates at startup`,
  `docs(theme): management templates`

**Stage checks:** `make test`, `make lint`, `make test-webui`.

**Review questions**

1. Is there any template expression left that compares a path or prefix?
2. Does an anonymous page differ from `master` in anything but the hash?
3. Contrast: verify the six new color pairs with numbers.

---

## Stage 1.3: Directories and upload

Read MGT 4.1 to 4.3, 8.

### Task 1.3.1: Virtual directories

**Files:** `manage_dirs.go`, `internal/index/theme/index.html`, tests

- [ ] Implement MGT 4.1. Note the texts and which query parameters survive.
- [ ] The page builds breadcrumbs with the rule "plain URL if the prefix has
  content for this viewer, else the virtual URL". Compute this with
  `Service.IndexFor` for each ancestor; stop asking after the first ancestor with
  content, because all above it have content too.

**Tests:** empty prefix of a restricted key; nested `a/b/c/` with content only in
`a/`; the redirect once content exists, keeping `result` and `undo` and dropping
unknown parameters; a path outside the prefix; a file at the same path.

- [ ] Commit: `feat(web): open empty directories`

### Task 1.3.2: New directory

- [ ] Implement MGT 4.2 as route `directory/new`; the toolbar links to it.

**Tests:** `docs`, `Ünïcode` in decomposed form (stored composed), `a/b`, `..`,
`.`, empty, 256 bytes, `api` at the root (reserved) and `api` inside `docs/`
(allowed), an existing file, an existing directory.

- [ ] Commit: `feat(web): create directories`

### Task 1.3.3: Upload

**Files:** `manage_upload.go`, tests

- [ ] Implement MGT 4.3 completely: order, limits, per-file results, both answer
  formats.
- [ ] For JSON requests the pipeline's failures use the JSON form.

**Tests:** three files succeed; the second of three exists: one and three are
stored; a file over the limit: `413`, `Connection: close`, and the server does not
read more than the limit plus 1 MiB (count bytes with a reader); the connection
breaks in file two: file one stays, no temporary file remains; a field after a
file; 9 non-file fields; 1001 files; a key revoked while file two streams: file
two is refused and its blob removed; names with a path, with a backslash, empty;
JSON for every code of the table; no file selected → "Select at least one file."

- [ ] Commit: `feat(web): upload with precise results`

### Task 1.3.4: Proxies

**Files:** `examples/nginx/common.conf`, `examples/caddy/Caddyfile` if it limits
bodies, `examples/README.md`, `test/e2e/web_test.go`

- [ ] Add `location /_vela/` as in MGT 8, before `location /`. Correct the comment
  that says the public side never accepts bodies.
- [ ] End-to-end test: sign in through nginx, upload 5 MiB through the form,
  download it signed in, get 404 anonymously; headers arrive once; no query,
  token or file name from a body in any log.

- [ ] `make test-e2e`, `make validate-examples` pass.
- [ ] Commit: `fix(examples): let web uploads through nginx`

**Review questions**

1. Follow one byte of an upload from the socket to `rename`. Where is it counted,
   hashed, limited, timed out?
2. What does a client see, and what remains on disk, for each way an upload can
   end early?
3. Can a file name in a multipart header influence anything but the last segment?

---

## Stage 1.4: Rename and move

Read MGT 4.4, 4.5, 7.

### Task 1.4.1: Rename

- [ ] Implement MGT 4.4 with `MoveBatch` and `Expect`.

**Tests:** file, symlink, directory with 3 files and a policy (policy moves,
signed link still works); unchanged name; name taken by a file, by a directory;
directory renamed to the name of a file; stale ID; stale revision shows current
values; renaming the key's own prefix is `404`; case-only rename `a` → `A`.

- [ ] Commit: `feat(web): rename entries`

### Task 1.4.2: Picker

**Produces:** `index.Picker{At string; Crumbs, Dirs []PickerDir}`,
`PickerDir{Prefix, Name string}`

- [ ] Implement the picker of MGT 4.5. New component `.picker` in the design
  document: the entry list with submit buttons that look like rows; purpose:
  choosing a directory in a form; not for navigation.
- [ ] Enter in the text field must submit "Move here", not the first `browse`
  button: put a visually hidden `<button name="go" value="1" tabindex="-1"
  aria-hidden="true">` first in the form.

**Tests:** browsing down and up keeps the selection; selected directories are not
offered; the prefix of a restricted key is the top; `browse` outside the prefix is
`404`; 1000 selected entries survive browsing.

- [ ] Commit: `feat(web): choose a directory without scripts`

### Task 1.4.3: Move

- [ ] Implement the submission. Destination of each entry: target prefix + base
  name, `Recursive` for directories.

**Tests:** one file; a mixed selection; a conflict in the last entry leaves the
first unmoved; a directory into itself and into its child; to where it already is
("Choose another directory."); into a new typed path; IDs, revisions + 1, signed
links and policies as MGT 7.1; destination outside the prefix is `404`.

- [ ] Commit: `feat(web): move entries`

**Review questions**

1. Which selections can put two objects on the same path, and what prevents it?
2. Is any form field trusted that the user could have changed, such as `at`?

---

## Stage 1.5: Metadata, visibility, directory settings

Read MGT 4.6 to 4.8.

### Task 1.5.1: Metadata of one entry

- [ ] Implement with "only changed fields are written". Compare tags as
  normalized lists, the expiry as its form string.

**Tests:** change one field, others and the seconds of the expiry unchanged; title
of an object with a past expiry (D10); clear the expiry; an expiry in the past →
field error; empty content type detects; symlink has no content type field and
posting one is refused; 33 tags → field error, all input kept; stale revision; no
change writes nothing (revision unchanged).

- [ ] Commit: `feat(web): edit metadata of one entry`

### Task 1.5.2: Visibility

**Tests:** file, directory with count (D12), mixed selection has nothing
preselected and is required; the anonymous view of a file changes from 200 to 404;
a signed link keeps working after `private`; the count appears before the button.

- [ ] Commit: `feat(web): change visibility`

### Task 1.5.3: Directory settings

**Tests:** create a rule (`revision` 0), change it, concurrent creation →
precondition message; root with a restricted key → `404`, with `admin` without
the "hidden" field; checkbox off is stored as false; title and description appear
on the page.

- [ ] Commit: `feat(web): edit directory settings`

**Review questions**

1. Can any form write a field the user did not change?
2. Does the page explain the difference between private, unlisted and hidden
   correctly and in the API's words?

---

## Stage 1.6: Selection and trash

Read MGT 4.9, 4.10, 5.4.

### Task 1.6.1: Selection mode and bulk

- [ ] "Select all" and "Cancel" are links. The selection bar shows only allowed
  actions. `bulk` dispatches as specified.

**Tests:** nothing selected; one entry gives the single form; entries from two
directories; a duplicate; 1000 and 1001 entries; an entry that disappeared → the
whole action fails and says which.

- [ ] Commit: `feat(web): select several entries`

### Task 1.6.2: Bulk metadata

**Tests:** each row of the table in MGT 4.6 alone and combined; nothing chosen;
clear the expiry (D11); adding a tag that would exceed 32 on one object rolls back
all.

- [ ] Commit: `feat(web): edit metadata of several entries`

### Task 1.6.3: Trash

**Tests:** file, directory, selection, legacy entry, each with name and location;
paging with 250 groups; restore to the original place and to another; conflict
shows the path and keeps the typed directory; restore after one member was
restored by the CLI and one purged; undo from the notice; undo with a foreign or
malformed ID shows no button; a member outside the prefix hides the group;
restoring something expired keeps it (existing rule).

- [ ] Commit: `feat(web): trash with groups and undo`

**Review questions**

1. Is every bulk action atomic? Force a failure in the last object of each.
2. Can the trash page or a restore error reveal a path outside the prefix?

---

## Stage 1.7: Browser tests and documentation

### Task 1.7.1: Browser tests without scripts

**Files:** `test/webui/manage.spec.js`

- [ ] Tagged `@noscript`, with `VELA_WEB_WRITE=on`, one test per task of a user:
  create a nested directory and upload into it; rename; move with the picker;
  edit metadata; change visibility of a directory; select all and trash; undo;
  restore elsewhere; read a conflict message and correct it with the input kept.
- [ ] Commit: `test(webui): file management without scripts`

### Task 1.7.2: Layout and accessibility

**Files:** `test/webui/layout.spec.js`

- [ ] For the index (normal, selection, virtual), each form with an error, the
  picker, trash and upload results: at 320, 640 and 1280 px, light and dark:
  no horizontal overflow (`scrollWidth <= clientWidth`), no axe violation of
  WCAG 2.2 A and AA, one `h1` at most, at most one primary button.
- [ ] Names: 255 bytes without a space, right-to-left text, emoji.
- [ ] Keyboard: open a row menu, reach every action, submit a form.
- [ ] Commit: `test(webui): layout and accessibility of management pages`

### Task 1.7.3: Documentation

- [ ] `docs/web-auth.md`: sessions may write when enabled; the pipeline; links to
  MGT. `docs/architecture.md`: routes, authority inside the transaction.
  `docs/configuration.md`: `VELA_WEB_WRITE`. SPEC section 21: one entry. AGENTS.md:
  invariant 14, invariant 3 (CSRF header), the map, "Do not" list.
  `docs/README.md`, `CHANGELOG.md` under Unreleased.
- [ ] Set the status line of MGT to "accepted, implemented".
- [ ] Commit: `docs(web): document web management`

**Stage checks:** everything in the README table except `test-oidc`.

---

## Plan review

Beyond the README rules:

1. **Try to break it.** With two keys, `a/` `rw` and `b/` `rw`: attempt every route
   with paths, selections, destinations, picker locations, group IDs and tokens of
   the other key. List what you tried.
2. **Races.** For each write: revoke the key, move the target, replace the file,
   and delete the directory between form and submit, and between check and
   transaction.
3. **Defects D1 to D12:** find the test for each and make it fail by undoing the
   fix.
4. **Compatibility.** Run the CLI of `v0.11.1` against this server through its main
   commands. Diff all REST answers used in `internal/server/*_test.go` against
   `master`.
5. **Texts.** Compare every text in MGT with the code literally.
6. **Not specified but plausible:** double submit of each form, browser back after a
   success, two tabs with the same form, a session that expires while a form is
   open. Each must end in a correct page.
