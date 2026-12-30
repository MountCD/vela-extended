# Web management

Status: accepted, implemented. Implemented by
[plan 01](../plans/01-file-management.md). Short name in plans: **MGT**.

This document defines writes from a browser session: routes, authority, forms,
messages and transactions. [webui-design.md](webui-design.md) governs how pages
look, [webui-drag-drop.md](webui-drag-drop.md) what scripts add on top, and
[user-access.md](user-access.md) what changes when the session belongs to an
account instead of an API key.

MUST, SHOULD and MAY have their usual meaning. Exact texts in quotation marks
are part of the contract and are covered by tests.

## 1. Switch

| Setting | Flag | Default | Rule |
| --- | --- | --- | --- |
| `VELA_WEB_WRITE` | `--web-write` | `off` | Refused at startup unless `VELA_WEB_AUTH=on` |

While it is off:

- every route of section 4 answers the same themed `404` as an unknown path;
- `Service.WebSession` returns a principal with scope `ro`;
- the HTML of anonymous and signed-in pages contains no management markup.

Turning it on never changes anonymous responses, except for the stylesheet hash.

## 2. Authority

### 2.1 Who may write

A session may write where its **current** key has scope `rw` or `admin` and the
path lies inside the key's prefix. A session of an `ro` key sees the same pages
as with the switch off.

| Operation | Needs |
| --- | --- |
| Open a virtual directory, upload, new directory | write on the directory |
| Rename, move | write on every source object, on every target path |
| Metadata, visibility | write on every affected object |
| Edit directory | write on the prefix; the root directory needs `admin` with an empty prefix |
| Move to trash | write on every affected object |
| List trash groups, restore | write on the original path of **every** member, and on every target path |

Symlinks: every operation acts on the symlink, never on its target.

### 2.2 The service decides, the template only hides

Handlers MUST NOT decide access. They call the service, and the service checks
scope and prefix itself. Templates receive ready-made booleans (section 6) and
never compare prefixes.

### 2.3 Authority is read again inside the transaction

A web request can outlive the authority it started with: an upload may stream
for an hour while the administrator revokes the key. Therefore:

- `Principal` has a field `Web bool`, set by `ResolveWebPrincipal`;
- `func (s *Service) current(ctx context.Context, r Reader, p Principal) (Principal, error)`
  returns `p` unchanged when `!p.Web`. Otherwise it loads the key by `p.KeyID`
  from `r`, returns `ErrUnauthorized` when it is missing or revoked, and else
  returns `p` with the key's current `Scope` and `Prefix`;
- every service method reachable from section 4 calls `current` as the **first**
  statement inside its `Update` closure, and then repeats its scope and path
  checks with the returned principal. The checks before the transaction stay:
  they fail fast, they are not authoritative.

Bearer requests keep today's behavior: they are authorized once per request.

### 2.4 What is disclosed

A path outside the viewer's authority answers exactly like a missing one:
themed `404`, title "Not found", text "There is nothing at this address.".
A management route never answers `403` for a path. `403` is used only for a
request that fails section 3, steps 4 and 6.

## 3. Request pipeline

Every management request passes these steps in this order. The order is part
of the contract, because it decides what a hostile request can learn or cost.

| # | Step | Failure |
| --- | --- | --- |
| 1 | Match the route by exact path | falls through to the public routes |
| 2 | Switch on, session valid, scope allows writing | `404` "Not found" |
| 3 | Method allowed for the route | `405` with `Allow`, "Method not allowed" |
| 4 | `POST` only: same origin (`sameOrigin`) | `403` "Forbidden", "Submit this form from Vela's own pages." |
| 5 | `POST` only: read the form within its body limit | `413` "Too large", "Select fewer entries and try again."; malformed: `400` "Bad request", "The form could not be read." |
| 6 | `POST` only: CSRF token matches in constant time | same answer as step 4 |
| 7 | Decode and validate fields | the form again, section 5.3 |
| 8 | Call the service | the form again, section 5.3 |
| 9 | Redirect | `303` to a local path with a result code, section 5.4 |

- Body limits: 4 MiB for routes that accept `selected`, 64 KiB for all others.
  The upload route has no total limit; section 4.3 limits its parts.
- The CSRF token is `base64url(SHA-256("vela-web-csrf:" + cookie value))`, in the
  form field `csrf` or, for the upload route only, in the header `X-Vela-CSRF`.
- For uploads, step 6 runs before the first file part is read.
- Every failure is a themed page made by `publicError`. `http.Error` MUST NOT be
  used by management handlers.
- When the session ends between steps 2 and 8 (`ErrUnauthorized` from the
  service), answer `401` "Signed out", "Your session has ended. Sign in and try
  again.", with the usual sign-in link in the footer.
- `GET` handlers never change state. `HEAD` is answered like `GET` without body.

All responses of these routes carry `Cache-Control: private, no-store`,
`Vary: Cookie`, the session CSP and `Referrer-Policy: same-origin`.

Access log: `route` is `manage-` plus the action name with `/` replaced by `-`,
for example `manage-trash-delete`. Paths of objects appear only in queries and
bodies of these routes, so they are never logged. Do not add them to log lines.

## 4. Routes

All paths start with `/_vela/`. `selected` may repeat. A path ending in `/`
means a directory with everything below it.

| Route | GET fields | POST fields | Success |
| --- | --- | --- | --- |
| `directory` | `path` | none (`405`) | page, or `303` to the plain URL |
| `directory/new` | `directory` | `directory`, `name` | `303` to the saved directory URL, or to `directory?path=…` before saved directories are available |
| `directory/edit` | `path` | `path`, `revision`, policy fields | `303` to the parent, `saved` |
| `upload` | `directory` | multipart, section 4.3 | `303` to the directory, `uploaded` |
| `rename` | `path` | `path`, `id`, `revision`, `name` | `303` to the directory, `renamed` |
| `move` | `path` | `selected`, `at`, `browse` or `go`, `directory` | `303` to the destination, `moved` |
| `metadata` | `path` | section 4.6 | `303` to the directory, `saved` |
| `visibility` | `path` | `selected`, `visibility`, `id`, `revision` | `303` to the directory, `saved` |
| `bulk` | none (`405`) | `directory`, `selected`, `action` | the form of the action, `200` |
| `trash` | `before` | none (`405`) | page |
| `trash/delete` | none (`405`) | `selected` | `303` to the directory, `trashed` |
| `trash/restore` | `id` | `id`, `directory` | `303` to the destination, `restored` |

`GET` forms for one entry use `path`; their `POST` sends it back as `selected`,
except in `rename`, `metadata` and `directory/edit`, which act on exactly one
entry through `path`. `bulk` with one selected entry renders the single form.

### 4.1 Virtual directories

The page `directory?path=P` opens a writable directory that has no saved
directory record or visible content. Saved directories follow ACC section 3.1.

- If the normal URL for `P` is available to the viewer, including an implicit
  ancestor of a readable saved directory under ACC section 6, answer `303` to
  `/P`, keeping only the
  query parameters `select`, `all`, `result`, `n` and `undo`.
- Otherwise render the ordinary index page for `P` with no entries, the empty
  text "This directory is empty. It is kept once it holds a file.", and the
  same toolbar as any writable directory.
- The virtual URL survives reload and bookmarks. Opening it alone stores
  nothing. Explicit creation through section 4.2 persists a saved directory.
- Breadcrumbs and `..` of a virtual page link to
  `/_vela/directory?path=…` for prefixes that have no content.

### 4.2 New directory

Form "New directory" with one field `name` ("Name"), button "Create directory".

- `name` MUST be one path segment: `api.CleanPrefix(directory + name + "/")` must
  succeed and equal exactly that string after NFC, and `name` must not contain
  `/`. Otherwise: field error "Use a name without slashes, control characters or
  a leading reserved word."
- A live object at `directory + name` gives "A file with this name already
  exists."; an existing directory with content or a saved directory gives
  "A directory with this name already exists." Return `409`, including on a
  concurrent duplicate submission, and preserve the existing directory,
  creator and grants.
- With saved directories (ACC section 3.1), success stores the directory and
  opens its normal URL. Before that feature is available, success opens the
  virtual directory.

### 4.3 Upload

The form has fields in this order: `csrf`, `directory` (hidden), `visibility`
(select, default `VELA_DEFAULT_VISIBILITY`), `file` (file input, `multiple`).
Order matters: the server reads the stream once, and everything before the
first `file` part must already be known.

Reading the stream:

1. Non-file parts are at most 8 KiB each and at most 8 in number. A non-file
   part after the first file part is a malformed form (`400`).
2. At the first file part: check CSRF, then `directory`, then `visibility`.
3. Each file calls `Service.Upload` with `IfNoneMatch: true`,
   `ContentLength: -1`, no content type (the server detects it) and the chosen
   visibility. The name is `part.FileName()`.
4. At most 1000 files per request; the next one fails the request with `400`.
5. A file over `VELA_MAX_UPLOAD` ends the request: do not read the rest. Set
   `Connection: close`, report this file as failed and answer with `413`.
6. Any other failure affects only its own file; reading continues.
7. A stream that breaks off keeps the files already committed. Uploads are
   independent of each other by design; nothing is rolled back.

Results. Each file yields `name`, `path`, `success`, `code`, `error`:

| `code` | Cause | `error` |
| --- | --- | --- |
| `exists` | `ErrAlreadyExists`, `ErrIsSymlink` | "A file with this name already exists." |
| `conflict` | `ErrPathConflict` | "A file or directory is in the way." |
| `invalid_name` | `ErrInvalidPath` | "This name cannot be used." |
| `too_large` | `ErrTooLarge` | "The file is larger than the upload limit of SIZE." |
| `interrupted` | `ErrUploadInterrupted` | "The upload was interrupted." |
| `forbidden` | `ErrForbidden`, `ErrNotFound`, `ErrUnauthorized` | "You can no longer write here." |
| `failed` | anything else, logged with the request ID | "The upload failed. Try again." |

- HTML, all succeeded: `303` to the directory with `result=uploaded&n=COUNT`.
- HTML, at least one failed: `200`, the upload form with an error notice
  "N of M files were not uploaded." and a `.table` of all results.
- `Accept: application/json` (exact match): `200` and
  `{"results":[…]}` once at least one file was read. Request-level failures are
  `{"error":{"code":…,"message":…}}` with codes `signed_out` (`401`),
  `bad_form` (`400`, `403`), `too_large` (`413`). A JSON client never receives
  the themed `404`: without a valid session it gets `401 signed_out`.

### 4.4 Rename

One entry at a time. The field `name` holds the current base name. The new path
is the parent directory plus `name`, plus `/` for a directory. Name rules and
messages are those of section 4.2. An unchanged name redirects without a write.

For a file or symlink the form carries `id` and `revision`; the service fails
with `ErrPreconditionFailed` when the object at `path` has another ID or
revision. Directories have neither; the transaction resolves them by path.

### 4.5 Move and the directory picker

The move form works without scripts and without typing a path:

- It lists the selected entries, then "Destination" with the current location
  `at` as breadcrumbs, then the directories below `at`.
- Every crumb and every directory is a submit button
  `<button name="browse" value="PREFIX">`. Submitting one renders the form again
  at that location (`200`) with the same selection. Nothing is written.
- Below follows an optional text field `directory`, "Or enter a directory", hint
  "It is created if it does not exist."
- The primary button is `<button name="go" value="1">` "Move here". The destination
  is the cleaned text field when it is not empty, otherwise `at`.
- The picker offers only directories the viewer can write to, and leaves out the
  selected directories themselves. Source of the list: `Service.IndexFor(at)`;
  `ErrNotFound` means no children.

A submission with neither `browse` nor `go` renders the form (`200`).

### 4.6 Metadata

One entry (`path`): fields `title`, `description` (textarea), `tags` (comma
separated), `content_type` (files only), `disposition` (`inline`, `attachment`),
`expires_at`, plus hidden `id` and `revision`.

- **Only changed fields are written.** The handler loads the object, compares
  every submitted value with the value the form was rendered from, and puts only
  differences into the patch. This keeps the seconds of an expiry that the form
  shows in minutes, and allows editing the title of an object whose expiry has
  already passed. No difference: redirect without a write.
- `expires_at` is `<input type="datetime-local">`, value format
  `2006-01-02T15:04`, label "Expires (UTC)", optional. Empty clears the expiry.
- An empty `content_type` asks the server to detect it (`patch.ContentType.Null`).

Several entries (`selected`): "Edit metadata of N entries". Every control has a
neutral state, and neutral means "leave as it is":

| Control | Values |
| --- | --- |
| `tag_action` | `keep` (default), `add`, `remove`, `replace` |
| `tags` | used unless `tag_action=keep`; empty with `replace` removes all tags |
| `disposition` | empty "Keep" (default), `inline`, `attachment` |
| `expires_action` | `keep` (default), `set`, `clear` |
| `expires_at` | used only with `expires_action=set` |

Title, description and content type are not offered for several entries. If
everything is neutral: form error "Choose at least one change."

### 4.7 Visibility

Radio group `visibility`: `public` "Public: listed and open to everyone",
`unlisted` "Unlisted: open to anyone with the URL", `private` "Private: only
with a key or a signed link". The current value is preselected when all affected
objects share it; otherwise nothing is preselected and the field is required.

When the selection contains a directory, the form shows before the button:
"Changes N files. Files added later are not affected." N comes from
`Service.CountSelection` (section 7.2). Signed links keep working whatever the
visibility; the hint under `private` says so: "Existing signed links keep
working until they expire."

### 4.8 Directory settings

`directory/edit` edits the directory's own policy: `title`, `description`,
`index` and `noindex` (`inherit`, `on`, `off`), `hidden` (checkbox). Labels:
"Title", "Description", "Public index", "Hide from search engines", "Hide from
the parent listing". `revision` is `0` when no rule exists yet, which maps to
`IfNoneMatch`; any other value maps to `IfMatch`. For the root directory the
checkbox is absent. The change applies to the policy only, never to files.

### 4.9 Bulk

Selection mode is the same directory page with `?select=1`; `&all=1` renders
every box checked. "Select all" and "Cancel" are links, not submits.

The page's checkboxes and the buttons of the selection bar belong to the form
`#bulk` (`POST bulk`). `action` is `move`, `metadata`, `visibility` or `trash`.
`trash` runs immediately; the others render their form with the selection as
hidden `selected` fields. No selection: `400` page "Nothing selected", "Select
files or directories first."

Limits, checked by the service: at most 1000 selected entries, all from one
directory, no duplicates, never the root.

### 4.10 Trash

`trash` lists groups, newest first, 100 per page, as a `.table` with columns
Name, Location, Items, Deleted, and an action. `before` is the cursor (the
`seq` of the last row); "Next" and "Previous" are links, "Previous" being the
first page. Empty: "The trash is empty."

| Group kind | Name | Location |
| --- | --- | --- |
| `file` or legacy entry | base name | parent directory |
| `directory` | directory name with `/` | parent directory |
| `selection` | "N selected entries" | the common parent |

A group appears only if the viewer can write to the original path of every
remaining member; otherwise it is left out without a trace.

Restore form: name, count, and an optional field `directory`, "Restore to", hint
"Leave empty to use the original location." A conflict keeps the form open with
"Something already exists at PATH. Choose another directory." Restore is all or
nothing. After individual restores or purges through the CLI, the remaining
members are restored together.

"Undo" in a notice posts the group ID to `trash/restore` without a destination.

There is no "delete permanently" in the web interface.

## 5. Forms and messages

### 5.1 One page model

All forms use `index.ManagePage` and `manage.html`. A form is a list of `Field`
values with name, label, type, value, options, hint and error. Handlers never
write HTML.

### 5.2 Entered values survive

When a form is rendered again, every non-secret field shows what the user
submitted, not the stored value. The first field with an error has `autofocus`.
Its error replaces its hint and is linked with `aria-describedby`. An error that
belongs to no field is a `role="alert"` notice above the form.

### 5.3 Service errors

One function maps service errors to answers; handlers do not inspect errors.

| Error kind | Status | Text |
| --- | --- | --- |
| `ErrInvalidPath`, `ErrInvalidRequest` | 422 | on the field that caused it; else the service's message with a capital first letter and a period |
| `ErrAlreadyExists` | 409 | "Something already exists at PATH." PATH from `details.path` or the first of `details.conflicts`; more than one: "Something already exists at PATH and N more places." |
| `ErrPathConflict` | 409 | "A file or directory is in the way at PATH." |
| `ErrConflict` with `details.conflicting_policies` | 409 | "The destination already has directory settings. Remove them or choose another directory." |
| other `ErrConflict` | 409 | the service's message with a capital first letter and a period |
| `ErrPreconditionFailed` | 412 | "This entry changed since you opened the form. Check the current values and try again." The form is re-rendered with **current** stored values and the new revision |
| `ErrTooLarge` | 413 | section 4.3 |
| `ErrNotFound`, `ErrForbidden` | 404 | themed page, section 2.4 |
| `ErrUnauthorized` | 401 | themed page, section 3 |
| anything else | 500 | themed "Internal error"; details only in the log |

The service's own messages are safe to show; they are the same ones the API
returns. Never show an error that is not a `*service.Error`.

### 5.4 Result notices

After a successful write the redirect carries `result`, optionally `n` (decimal,
1 to 1000000) and `undo` (a valid ID by `ids.Valid`). Unknown or malformed
values are ignored. Text comes only from this table:

| `result` | Text |
| --- | --- |
| `saved` | "Changes saved." |
| `uploaded` | "Uploaded 1 file." / "Uploaded N files." |
| `renamed` | "Renamed." |
| `moved` | "Moved 1 entry." / "Moved N entries." |
| `trashed` | "Moved to trash." with an "Undo" button when `undo` is valid |
| `restored` | "Restored 1 file." / "Restored N files." |

Redirect targets are built by one helper from a validated prefix:
`/_vela/directory?path=…&result=…`. No request value is used as a URL.

## 6. Actions for templates

The server tells templates what is possible; templates render only that. This
type is the contract that account access later fills differently:

```go
// Actions lists what the current viewer may do with one entry or directory.
type Actions struct {
	Open, Download                       bool
	Rename, Move, Trash                  bool
	EditMetadata, EditVisibility         bool
	EditDirectory                        bool
	Upload, NewDirectory, Select         bool
	Drop                                 bool
	Share                                bool
}
```

- `Page.Can`, `Dir.Can` and `File.Can` have this type and are tagged `json:"-"`.
- They are all false without a writable session.
- `Actions` replaces the `Writable` booleans of the unfinished implementation.
- `Share` stays false until [user-access.md](user-access.md) is implemented.

## 7. Service contract

### 7.1 Transactions

One `store.Update` per submitted form. Resolve and check everything, then
write; the first failure rolls back the whole batch, including directory
policies. Moves keep IDs and revisions increase by one. A batch never
overwrites: conflicts fail.

### 7.2 Functions

| Function | Note |
| --- | --- |
| `current(ctx, r, p)` | section 2.3 |
| `Precondition{ID string; Revision int64}` | new type. Zero fields are not checked; a mismatch is `ErrPreconditionFailed`. The ID is needed because a deleted and re-created file starts at revision 1 again |
| `PatchObject(ctx, p, path, patch, Precondition)` | new; `Patch` calls it with only the revision and stays unchanged for REST |
| `MoveBatch(ctx, p, requests, MoveOptions)` | gains `MoveOptions{Expect Precondition}`, allowed only with a single non-recursive request |
| `PatchBatch(ctx, p, paths, BatchPatch)` | exists; content type stays refused |
| `CountSelection(ctx, p, paths) (int, error)` | read only, same selection rules as the batches |
| `TrashBatch(ctx, p, paths)` | exists |
| `ListTrashGroups(ctx, p, before int64, limit int) ([]TrashGroup, next int64, error)` | gains paging |
| `RestoreGroup(ctx, p, id, destination)` | exists |
| `IndexFor`, `Upload`, `Patch`, `PatchDir`, `ShowDir`, `Stat` | exist |

REST and CLI behavior MUST stay unchanged, including error codes and messages.

## 8. Proxies

The reference nginx configuration limits everything outside `/api/` to 1 KiB of
request body. Management needs its own location before `location /`:

- `location /_vela/`: `proxy_request_buffering off`, no own
  `client_max_body_size` (it inherits the server's), the same two `add_header`
  lines as its neighbors.
- A form upload sends all its files in one request, so the proxy limit applies
  to their sum. The upload queue sends one request per file. Document both.

## 9. Themes

- `manage.html` is optional in a custom theme and falls back to the embedded one.
- `index.Load` renders, at startup, one writable index page in normal and in
  selection mode and one management form with an error, so that a broken theme
  stops the server instead of failing on the first write.
- [theme.md](../theme.md) lists `Can`, `ManagePage` and `manage.html`.

## 10. Compatibility and records

- Golden fixtures change only in the stylesheet hash. Regenerate them in the same
  commit as the stylesheet change.
- Record in SPEC section 21: web sessions may write when `VELA_WEB_WRITE=on`, and
  the browser may send a CSRF header. Update AGENTS.md invariant 14 and
  [web-auth.md](../web-auth.md) in the same pull request.

## 11. Out of scope

Permanent deletion, signed links, symlink creation, search, sorting, previews,
text editing, and storage quotas in the web interface.
