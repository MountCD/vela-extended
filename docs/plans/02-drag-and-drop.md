# Plan 02: Drag and drop

**Goal:** uploads with progress, cancel and retry; files and folders dropped from
the computer; entries moved by dragging. All of it on top of the forms of plan 01.

**Branch:** `plan/02-drag-and-drop`, from `master` after plan 01.

**Specifications:** [DND](../specs/webui-drag-drop.md) (complete),
[webui-design](../specs/webui-design.md) sections 5, 7, 9.

**Architecture:** three independent ES modules, no imports between them, events on
`document`. The server marks drop targets; scripts never decide permissions.

## Global constraints

- Pages keep working with scripts off, unchanged from plan 01.
- No CSP change, no inline script or style, no library, no browser storage.
- Anonymous and read-only pages load no script.
- File names and server texts only through `textContent`.
- The server code changes only where a task says so.

The three existing files are a sketch. Rewrite them; keep what matches DND. Known
differences: `drag-drop.js` imports the others without a content hash, derives
targets by decoding link paths, attaches listeners per row; `upload.js` allows
canceling after everything was sent and never refreshes the list.

---

## Stage 2.1: Page contract

Read DND 1, 2.

### Task 2.1.1: Markup for scripts

**Files:** `internal/index/{page.go,theme/index.html}`, `internal/server/public.go`,
`manage.go`, tests

- [ ] Attributes of the table in DND 2: `data-directory`, `data-visibility`,
  `data-max-bytes` on `#bulk`; `data-path` on rows with `Can.Move`; `data-drop` on
  directory rows with `Can.Drop`, on `..` and breadcrumbs whose directory the
  viewer can write to; `data-upload` on the upload link.
- [ ] `Crumb` gains `Can Actions` and `Prefix string`, `Page` gains `ParentCan
  Actions`, all `json:"-"`. `index.Session` gains `MaxUpload int64 json:"-"`.
- [ ] Script elements at the end of the content block, each with `type="module"`
  and `asset`, under the conditions of DND 1.

**Tests:** a writable page has exactly the expected attributes for a key with
prefix `a/b/` (nothing on `a/` or the root); an `ro` session and anonymous pages
have no `data-` attribute and no script; every script URL carries `?v=`; golden
fixtures unchanged.

- [ ] Commit: `feat(index): mark drop targets and load modules`

### Task 2.1.2: Selection module

**Files:** `theme/assets/selection.js`, `test/webui/selection.spec.js`

- [ ] The module adds a count ("3 selected", `role="status"`), disables the bar's
  buttons while nothing is selected, intercepts "Select all" to check all boxes,
  and reacts to `vela:list`.

**Tests (browser):** count, disabled buttons, select all without a reload, the
same page with scripts off still works.

- [ ] Commit: `feat(web): live selection count`

**Review questions**

1. Can a drop target appear that the server would refuse?
2. Load a page, then restart the server with a changed module. Which copies can
   the browser run together?

---

## Stage 2.2: Upload queue

Read DND 3, 7.

### Task 2.2.1: Queue

**Files:** `theme/assets/{upload.js,style.css}`, `test/webui/upload.spec.js`,
fixtures, design document

- [ ] Implement the state table of DND 3.2 as one function `transition(item,
  state, text)` that is the only place that changes a row. `XMLHttpRequest`, because
  `fetch` reports no upload progress.
- [ ] Count running uploads in one variable that is changed only in
  `transition`.
- [ ] Panel, texts and buttons of 3.1 and 3.2; picker of 3.4.
- [ ] Style `.upload` as in DND 6, recorded in the design document.

**Tests (browser):** cases 1 to 4 and 9 of DND 8. Slow the server down with
`page.route` to hold requests, so that states are observable without waiting.
Also: retry of a canceled file runs last; a file over the limit makes no request;
a file name with HTML shows as text; the button names contain the file name.

- [ ] Commit: `feat(web): upload queue with progress, cancel and retry`

### Task 2.2.2: Idle

- [ ] Implement DND 3.3: refresh of the list, virtual directories, `beforeunload`.

**Tests (browser):** the list shows new files without a reload while a failed row
stays; the first upload into a virtual directory leads to the plain URL; the
refresh keeps the scroll position; case 10 of DND 8; a failing refresh shows the
link.

- [ ] Commit: `feat(web): refresh the list after uploads`

**Review questions**

1. Go through all pairs of states and events (progress, load, error, abort, click,
   offline). Is any of them unhandled or counted twice?
2. Which text appears when the server has stored the file but the answer is lost?
3. Does a screen reader hear one message per finished file, not one per percent?

---

## Stage 2.3: Dropping files and folders

Read DND 4.

### Task 2.3.1: Files

**Files:** `theme/assets/{drag-drop.js,style.css}`, `test/webui/drop.spec.js`

- [ ] External drags as specified: prevent the browser's default everywhere, one
  highlight, targets, `dropEffect`.

**Tests (browser):** case 5 of DND 8, by dispatching `drop` with a `DataTransfer`
built in the page. A drop on the header uploads nothing and does not leave the
page.

- [ ] Commit: `feat(web): drop files to upload`

### Task 2.3.2: Folders

- [ ] Implement DND 4.1. The walk is an `async` function that returns `{files,
  notes, tooLarge}` and is separated from the event handler.
- [ ] `vela:upload` carries the notes; the panel shows them.

**Tests (browser):** case 6. `DataTransfer` built by a script has no entries, so
test the walk with fake entry objects injected through a `drop` event whose
`items` are stubs: 250 files in one directory (three `readEntries` calls), an
empty folder, `.DS_Store`, an unreadable file, 1001 files, 33 levels. The server
then holds the expected paths.

- [ ] Commit: `feat(web): drop folders with their structure`

**Review questions**

1. Is `webkitGetAsEntry` called for every item before the first `await`?
2. What happens with a folder whose name contains a backslash or a control
   character?
3. Two folders dropped together, 600 files each: what does the user see?

---

## Stage 2.4: Dragging entries

Read DND 5.

### Task 2.4.1: Move by dragging

- [ ] Before implementing DND 5, rename
  `test/webui/drag.stage-2.4.1.js` to
  [`test/webui/drag.spec.js`](../../test/webui/drag.spec.js) and run the original regression test. Keep its
  assertions for the draggable attribute, destination URL and moved file.
- [ ] Implement DND 5 with a real form submission.

**Tests (browser):** case 7 of DND 8; a checked row drags the whole selection, an
unchecked row only itself; onto `..` and a breadcrumb; the target validity rule for
`a/` onto `a/` and `a/b/`; a drag from a second window does nothing; dragging text
or a link does nothing.

- [ ] Commit: `feat(web): move entries by dragging`

### Task 2.4.2: Documentation

- [ ] Design document: `.drop-target`, `.upload`, `.picker` in section 4, a row in
  section 11 for the refresh of the list by script. `docs/theme.md`: attributes,
  events, modules; that custom themes may replace each module. CHANGELOG.
- [ ] DND status "accepted, implemented".
- [ ] Commit: `docs(web): drag and drop`

**Review questions**

1. Does a drag ever change anything without the server's form handler?
2. Is every action that dragging offers also reachable by keyboard and touch?

---

## Plan review

Beyond the README rules:

1. Run the whole of plan 01's browser suite with scripts **on** as well. Nothing may
   behave differently except what DND describes.
2. Test in Firefox by hand or with Playwright's Firefox: picker, queue, drop, folder
   drop, internal drag. Record differences.
3. Network conditions: offline in the middle, a proxy that answers `502`, `413`
   from nginx (HTML instead of JSON), a very slow server.
4. Look for listeners and nodes that pile up after ten refreshes of the list.
5. Read each module for `innerHTML`, string-built URLs, and values from
   attributes that are used without encoding.
