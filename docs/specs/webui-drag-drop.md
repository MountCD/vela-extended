# Drag and drop, upload queue

Status: accepted, implemented. Implemented by
[plan 02](../plans/02-drag-and-drop.md). Short name in plans: **DND**.

Scripts here only make a working page more convenient. Every task remains
possible through the forms of [webui-management.md](webui-management.md) (MGT),
with the same routes, the same checks and the same messages.

## 1. Modules

| File in `theme/assets/` | Loaded when | Does |
| --- | --- | --- |
| `selection.js` | selection mode | count, enable buttons, "select all" without a reload |
| `upload.js` | `Page.Can.Upload` | the queue panel, file picker, list refresh |
| `drag-drop.js` | `Page.Can.Drop` or `Page.Can.Upload` | drop targets and drag sources |

Rules:

- **No module imports another.** Each is a separate `<script type="module">` whose
  URL comes from the `asset` helper. An `import './x.js'` would have no content
  hash and could run an old copy next to a new one for an hour after an upgrade.
- Modules talk through `CustomEvent`s on `document` (section 2).
- No library, bundler, inline script, `innerHTML`, `eval` or browser storage.
  Text goes in through `textContent`.
- Pages without write access load no script. Anonymous pages load none at all.
- Event listeners for rows are attached to `document` and use
  `event.target.closest(…)`, because the list is replaced after uploads.
- A module that finds none of its elements does nothing and logs nothing.
- One module stays below 250 lines. Style: no semicolons, two spaces, `const`.

## 2. Page contract

The server renders everything a script needs; scripts never derive permissions
or decode paths from links.

| Element | Attribute | Meaning |
| --- | --- | --- |
| `form#bulk` | `data-directory` | current prefix, may be empty |
| | `data-visibility` | default visibility for uploads |
| | `data-max-bytes` | `VELA_MAX_UPLOAD` in bytes |
| | field `csrf` | token for forms and the `X-Vela-CSRF` header |
| `.entry[data-path]` | `data-path` | object path, directories end in `/`; present only if `Can.Move` |
| any drop target | `data-drop` | the prefix that receives the drop; present only if the viewer can write there |
| upload link | `data-upload` | marks the toolbar link that opens the picker |

Elements that can carry `data-drop`: directory rows, the `..` row and breadcrumb
links. The current directory needs no attribute: `main` belongs to the shared
layout, so a drop inside `main` without a closer `data-drop` means
`data-directory`, and the highlighted element is the list (`.entries`, or
`.empty` when there is none).

Events on `document`:

| Event | `detail` | Sent by |
| --- | --- | --- |
| `vela:upload` | `{files: [{file, directory}], notes: [string]}` | `drag-drop.js`, picker |
| `vela:before-list-refresh` | none, cancelable while an accepted drop is being read or an internal drag is active | `upload.js` before fetching or applying the list |
| `vela:drag-canceled` | none, wakes a deferred list refresh | `drag-drop.js` when an internal drag ends without submitting a move |
| `vela:list` | none | `upload.js` after it replaced the list |

## 3. Upload queue

### 3.1 Panel

`upload.js` creates `section.upload` with the heading "Uploads" directly after
the toolbar on first use. A summary line with `role="status"` changes only when a
file finishes, never per progress event. One row per file:

```text
Uploading 3 files

report.pdf       ████████████░░░░    75%   Cancel
photo.png        ████████████████   Uploaded
archive.zip      ░░░░░░░░░░░░░░░░   Waiting   Cancel
```

The row shows the path relative to the current directory, a `progress` with
`aria-label`, a state text and at most one button. The button's accessible name
contains the file name ("Cancel report.pdf").

### 3.2 States

At most three uploads run at once, in the order added. One file is one request:
`POST /_vela/upload`, `Accept: application/json`, `X-Vela-CSRF`, and a `FormData`
with `directory`, `visibility`, `file` in this order.

| State | Text | Button | Leaves to |
| --- | --- | --- | --- |
| waiting | "Waiting" | Cancel | uploading; canceled |
| uploading | "N%" | Cancel | saving at 100% sent; failed; canceled |
| saving | "Saving" | none | done; failed |
| done | "Uploaded" | none | final |
| failed | the message, below | Retry, or none if final | waiting |
| canceled | "Canceled" | Retry | waiting |

- **Done means the server said so**: status `200` and `results[0].success`. Bytes
  sent are not success.
- There is no Cancel in `saving`: the server may already have committed.
- A file larger than `data-max-bytes` fails at once with "The file is larger than
  the upload limit of SIZE." and is final.
- Retry puts the file at the end of the queue with progress reset.

| Failure | Text | Final |
| --- | --- | --- |
| result `code` `exists` | "A file with this name already exists." | no |
| `invalid_name`, `too_large` | the server's `error` | yes |
| other result codes | the server's `error` | no |
| `401 signed_out` | "Your session has ended. Sign in again, then retry." and **stop starting new uploads** until a retry | no |
| other status or invalid JSON | "The upload failed. Try again." | no |
| network error | "Connection lost. Check whether the file arrived before you retry." | no |

The last text exists because a connection can break after the commit; the retry
then reports `exists`, which is correct and harmless.

### 3.3 When the queue is idle

Idle means nothing waiting, uploading or saving. Defer the refresh while an
accepted drop is still being read or an internal drag is active. If the drag
ends without a move, retry the deferred refresh. Then, if at least one upload
finished since the last refresh:

1. Fetch `location.pathname + location.search` as HTML with `credentials:
   'same-origin'`.
2. Parse it with `DOMParser`, take the new `main > .entries` or `main > .empty`,
   and replace the current one. Nothing else on the page changes.
3. Dispatch `vela:list`. If the fetch fails or the element is missing, show the
   link "Refresh list" in the panel instead.

When the page is a virtual directory that now has content, the server redirects
the fetch; the script then calls `location.replace(response.url)` only if every
upload succeeded and the queue has no drop notes. Otherwise it replaces the
list as above.

Failed rows stay until the page is left. While anything is waiting, uploading or
saving, a `beforeunload` handler asks for confirmation; it is removed when idle.

### 3.4 Picker

`upload.js` turns the toolbar's upload link into a file picker: a click without
modifier keys opens a hidden `<input type="file" multiple>` and enqueues the
chosen files for the current directory with the default visibility. A click with
a modifier key follows the link to the form, which also offers other
visibilities.

## 4. Files from the computer

A drag counts as external when `event.dataTransfer.types` includes `Files` and
no internal drag is active.

| Dropped on | Uploads to |
| --- | --- |
| the list or free space in `main` | the current directory |
| a directory row | that directory |
| `..` | the parent directory |
| a breadcrumb | that ancestor |
| the page of an empty virtual directory | that directory, which the first file makes permanent |

- For any external drag over the document, `dragover` and `drop` are always
  `preventDefault`ed. Otherwise a near miss makes the browser open the file and
  leave the page. Outside a target, `dropEffect` is `none`.
- The highlighted element is the closest one with `data-drop`, else the list as
  described in section 2; exactly one at a time, class `.drop-target`, cleared on `dragleave` of the window, `drop` and
  `dragend`.

### 4.1 Directories

A dropped directory is uploaded with its structure: file `a/b/c.txt` inside the
dropped `photos` goes to `TARGETphotos/a/b/`.

- Read `webkitGetAsEntry()` for **all** items synchronously, before the first
  `await`: the browser empties the `DataTransfer` afterwards. Without that method
  use `dataTransfer.files`.
- `readEntries` returns at most 100 entries per call; call it until it returns an
  empty array.
- Walk depth first in name order. Skip `.DS_Store`, `Thumbs.db` and `desktop.ini`.
- Limits: 1000 files and 32 levels per drop. Over a limit, upload **nothing** and
  show "This folder is too large to upload here: at most 1000 files and 32 levels
  at once. Use the vela command line for larger trees."
- Empty directories cannot be stored. After the walk show one note: "N empty
  folders were skipped."
- A file that cannot be read yields a failed, final row "This file could not be
  read." Other files continue.

## 5. Moving inside Vela

- `drag-drop.js` sets `draggable` on `.entry[data-path]` at start and after every
  `vela:list`. The server never renders the attribute.
- On `dragstart`: if the row's checkbox exists and is checked, the source is the
  whole selection, else only this row. Set the data type
  `application/x-vela-move` and `effectAllowed = 'move'`. Keep the source paths in
  a module variable. A drag from another window has no such variable and is
  ignored.
- A target is valid if its `data-drop` differs from `data-directory` and does not
  start with any source path that ends in `/`. That refuses a directory onto
  itself or into its own subtree.
- On drop, build and submit a real form: `POST /_vela/move` with `csrf`,
  `selected` for each source, `at` and `directory` set to the target, `go=1`. The
  browser navigates. Success and every error, including a conflict or a request
  for confirmation, are the server's ordinary pages.
- The script never moves anything with `fetch` and never edits the list itself.

## 6. Style additions

Recorded in [webui-design.md](webui-design.md) section 4 by the plan that
implements them:

| Class | Purpose | Rules |
| --- | --- | --- |
| `.drop-target` | the one element that will receive a drop | `--accent-soft` background, 2 px `--accent` outline, text in `--text`; never color alone, the outline is required |
| `.upload` | queue panel | one surface like the entry list; rows stack below 640 px: name, progress, state and button; no animation |

Dragging has no touch or keyboard equivalent by nature. The "Move" action, the
selection bar and the upload link are the equivalents and stay visible.

## 7. Security

- The CSP does not change. Scripts are same-origin files.
- File names and server texts are untrusted: `textContent` only.
- The CSRF token is read from the form at the time of each request.
- The upload route enforces everything itself; client checks save time only.

## 8. Tests

Browser tests live in `test/webui/` and run against a real `velad` (plan 00).
Each of these is one test:

1. Upload two files by picker; progress reaches "Uploaded"; list shows both.
2. Four files: never more than three requests in flight.
3. Cancel a running upload; the file does not exist; Retry succeeds.
4. A name that exists fails with its text; other files finish.
5. Drop on the list, a row, `..`, a breadcrumb, and an empty virtual directory.
6. Drop a directory tree with an empty folder and `.DS_Store`.
7. Drag one row onto a directory; drag a checked selection; drag onto itself is
   refused; a conflict shows the server's form.
8. Scripts disabled: no `draggable`, no panel, the upload link opens the form.
9. A session that ends mid-queue stops the queue and keeps failed rows.
10. Leaving the page during an upload asks for confirmation; when idle it does not.
