# WebUI design

Status: accepted. This document fixes the visual and interaction style of the
Vela WebUI and defines how it grows. It binds the embedded theme in
[`internal/index/theme/`](../../internal/index/theme/) and every page added to
it. Custom themes (`VELA_THEME_DIR`) are free to look different; their contract
is [theme.md](../theme.md).

It describes style, not features. A component listed here is a rule for *when*
that function is built, not a decision to build it. Features need their own
specification, and [SPEC.md](../SPEC.md), [SPEC-web.md](../SPEC-web.md) and the
security invariants in [AGENTS.md](../../AGENTS.md) win over this document. In
particular, write controls appear when web management is enabled and the
viewer has permission to use them.

MUST, SHOULD and MAY have their usual meaning. Items marked **reserved** are
agreed but not implemented; the first change that needs one adds it exactly as
written here.

## 1. Principles

1. **The file list is the interface.** Everything else supports finding, reading
   or acting on a file. No dashboards for their own sake, no decoration.
2. **Quiet by default.** The normal state is unmarked. Only exceptions get an
   icon, a color or a message: a public file has no flag, a healthy server has
   no green badge.
3. **Function appears where it is needed.** Actions live next to what they act
   on and only for viewers who can use them. A control the viewer's key does
   not permit is not rendered, rather than disabled.
4. **One way to do each thing.** Reuse a component before varying it, and vary
   it before inventing one (section 9).
5. **HTML first.** Every task works with links, forms and CSS. JavaScript only
   makes a working page more convenient (section 7).
6. **Same page for everyone, plus what a session adds.** There is no separate
   admin look. Anonymous markup does not change because signed-in features
   were added.

Anti-goals: a client-side application, a component library or CSS framework, a
build step for the theme, web fonts, illustrations, gradients, decorative
shadows, and toggles for appearance. Light and dark follow the system.

## 2. Tokens

All colors are custom properties in `:root` of `style.css`, each with a light
and a dark value. Rules outside those two blocks MUST NOT contain color
literals.

### Color

| Token | Light | Dark | Role |
| --- | --- | --- | --- |
| `--bg` | `#f6f6f3` | `#111214` | Page background |
| `--surface` | `#ffffff` | `#18191c` | Lists, fields, tooltips, menus; text on filled buttons |
| `--text` | `#1c1c1f` | `#e7e7ea` | Primary text |
| `--muted` | `#6c6c72` | `#9b9ba3` | Secondary text, flags, inactive navigation |
| `--border` | `#e3e3de` | `#2a2b30` | Hairlines between and around surfaces |
| `--hover` | `#f2f2ee` | `#202125` | Hovered row, crumb or menu item |
| `--accent` | `#3653d3` | `#8fa3ff` | Links in text, focus, the primary action |
| `--accent-soft` | `#e9edff` | `#232945` | Tags, selected rows |
| `--k-*` | see `style.css` | see `style.css` | File kind icons only |
| `--flag-symlink` | `#228be6` | `#4dabf7` | Symlink flag only |
| `--border-strong` | `#85858c` | `#74747d` | Edges of fields, checkboxes and secondary buttons |
| `--danger` | `#c92a2a` | `#ff8787` | Irreversible actions, errors |
| `--warning` | `#a34a00` | `#ffc145` | A state that needs attention |
| `--success` | `#237032` | `#69db7c` | Confirmation of a finished action |

Contrast against `--surface` in light and dark schemes respectively is
5.46:1 and 7.59:1 for danger, 5.94:1 and 10.85:1 for warning, and
6.11:1 and 10.07:1 for success.

- There is one accent. A new feature does not get its own color.
- Kind colors never carry any other meaning, and status colors never mark a
  file kind.
- Text MUST reach a contrast of 4.5:1, and control edges and focus outlines
  3:1, in both schemes, on every background they are used on. `--muted` text
  does not go on `--accent-soft` (4.48:1 in light); use `--text` there.
- Color never carries meaning alone: pair it with text or a labeled icon.

### Type

The system font stack from `body`; no web fonts. Monospace
(`ui-monospace, monospace`, reserved) is only for hashes, IDs and file content.

| Size | Weight | Use |
| --- | --- | --- |
| 72 | 750 | Status code of an error page, nothing else |
| 22 | 700 | The `h1` of a page that has one |
| 17 | 650 | Brand; section headings (`h2`, reserved) |
| 15 | 400 / 520 / 600 | Body / file names / button labels |
| 14 | 400 / 600 | Breadcrumbs and navigation / the current item |
| 13 | 400 | Metadata, details, field hints |
| 12 | 400 | Tags, tooltips, footer |

New text uses one of these rows. Numbers that line up in columns use
`font-variant-numeric: tabular-nums`.

### Space and shape

- Spacing steps: 2, 4, 6, 8, 10, 12, 16, 20, 28, 32, 40, 48, 56 px. New rules use
  no values in between; the few existing ones (14 and 18 px) stay.
- Radius: 14 for surfaces that hold content, 10 for fields and buttons, 6 for
  small interactive or floating elements, 4 for a flag, 999 for tags.
- Borders are 1 px. Depth comes from `--surface` on `--bg` plus a border, never
  from a shadow, including menus and dialogs.
- Focus is always `outline: 2px solid var(--accent); outline-offset: 2px` on
  `:focus-visible`. Never remove it without this replacement.
- No transitions or animations, except an indeterminate progress indicator,
  which MUST stop under `prefers-reduced-motion: reduce`.

### Icons

Icons come from the constant table in
[`icons.go`](../../internal/index/icons.go): 24×24 view box, no fill, stroke
1.75 in `currentColor`, round caps and joins. They render at 20 px in rows, 16 px
for flags and inside buttons, and 24 px in the brand. No icon fonts, emoji or
third-party icon packages. An icon beside its text label is `aria-hidden`; an
icon-only control MUST have an `aria-label`.

## 3. Page frame

One centered column, 980 px at most with 16 px side padding, for every page.
There is no sidebar.

```
V  Vela                              Files  Trash  Links  Server   header
/ docs / guides                                                    breadcrumbs
                                      [Search…]  Sort: name  Upload  toolbar
┌────────────────────────────────────────────────────────────────┐
│ ▤ ..                                                            │
│ ▤ images/                                12 files  2026-01-05   │ content
│ ▤ plan.pdf 🔒                              1.2 MB  2026-01-04 ⋯ │
└────────────────────────────────────────────────────────────────┘
Served by Vela 1.0   signed in: full access  sign out    Generated… footer
```

The toolbar is available for writable sessions. The frame's zones are fixed:

| Zone | Holds | Rules |
| --- | --- | --- |
| Header | Brand, then section links | Links are plain 14 px text; the current one has `aria-current="page"`, `--text` and weight 600. Only when the viewer has more than one section, at most five. Wraps below the brand on narrow screens; never a hamburger menu |
| Breadcrumbs | Location in the tree | File pages only. A crumb without a URL is text |
| Toolbar | Search, sort, page-level actions | Omitted when empty. At most one primary button |
| Content | One list, table, form or detail view | A page answers one question; a second topic is a second page |
| Footer | Version, session state, generation time | Sign-in and sign-out stay here, not in the header |

`main` contains the breadcrumbs, toolbar and content. Pages without breadcrumbs
start with an `h1` that names them. Every page has a unique `title` and works as
a plain URL: reload, back and sharing keep its state.

**Narrow screens.** There is one breakpoint, 640 px. Below it rows stack in the
order name, details, metadata; nothing is hidden that the wide view shows, and
the page MUST NOT scroll sideways at 320 px. Wide tables become stacked rows.

## 4. Components in use

These exist in the default theme. Extend them; do not build parallels.

| Component | Class | Rules |
| --- | --- | --- |
| Entry list | `.entries`, `.entry` | The view for files and directories. One surface, hairlines between rows, the name as the only link. Order: icon, name, flags; details below; metadata on the right |
| Flag | `.flag` through `flagIcon` | An exception in an object's state. Icon only, right after the name and outside its link, with tooltip and `aria-label`. SHOULD stay at two per row |
| Details | `.details` | Optional human metadata under the name: title, description, tags |
| Tag | `.tag` | User-assigned tags only, never status |
| Metadata | `.meta` | Two short facts, muted and aligned |
| Breadcrumbs | `.crumbs` | As in section 3 |
| Empty state | `.empty` | One muted sentence. MAY add one action that fills the list |
| Error page | `.error` | Status, title, one sentence, one way back. Never reveals whether something exists |
| Sign-in form | `.login` | One field, one button, nothing else |
| Buttons | `.button`, `.button-primary`, `.button-danger`, `.button-text` | Native links and buttons with visible keyboard focus |
| Forms | `.form` | Labels, hints and errors in a single column |
| Row actions | `.menu` | Native disclosure with permitted actions |
| Selection | `.selection` | Checkboxes and a bulk action bar |
| Notices | `.notice-error`, `.notice-success` | Icon and text above the content |
| Toolbar | `.toolbar` | Page actions that wrap on narrow screens |
| Tables | `.table` | Records stack below 640 px |
| Upload | `.form` | Native file input and submit button |
| Upload queue | `.upload` | One surface with hairlines. Each row shows the path, progress, state and an available action. Drop notes appear in the same panel. Rows stack below 640 px. No animation |
| Destination picker | `.picker` | Directory rows and breadcrumbs submit the current selection through the native move form |
| Drop target | `.drop-target` | Only the current eligible target is highlighted. Use `--accent-soft` for the background, `--text` for text and a 2 px `--accent` outline |

## 5. Management components

Section 4 lists the implemented components. The file page and server
overview remain reserved. Permission checks run on the server.
The management stylesheet changes the asset hash in the anonymous fixtures.

### Buttons: `.button`

| Variant | Look | Use |
| --- | --- | --- |
| Default | `--surface`, `--border-strong`, `--text` | Any action |
| `.button-primary` | `--accent` fill, `--surface` text | The main action, at most one per page |
| `.button-danger` | `--danger` text and border; filled only on a confirmation page | Irreversible action |
| `.button-text` | Looks like the footer's sign-out | Minor actions in running text |

A 15 px label, padding 8×16, radius 10. Something that navigates is an `a`;
something that changes state is a `button` in a `POST` form. Targets are at
least 24×24 px, and 40 px high under `pointer: coarse`.

### Forms: `.form`

A single column up to 420 px wide. The label is above the field, the hint below
it, and an error replaces the hint, linked by `aria-describedby`. A placeholder
is an example, not a label. Use native controls: `select`, `checkbox`, `radio`,
`input type="date"`. Optional fields say "optional"; required ones are unmarked.
A failed submission renders the form again with the entered values (never
secrets) and focuses the first invalid field with `autofocus`.

### Destination picker: `.picker`

Use the picker to choose a directory within a form. Ordinary navigation uses
links. The breadcrumbs wrap on narrow screens and long directory names wrap
inside their rows. Each row is a native submit button. Tab reaches the visible
buttons and Enter on a row browses that directory. A visually hidden first
submit button makes Enter in the text field submit "Move here". The server
renders each location with the same selection, without JavaScript.

### Row actions: `.menu`

A `details` element at the end of the row whose `summary` is an icon button
labeled "Actions for NAME". It opens a `--surface` list with a border and radius
6. It is always visible, not only on hover. Order: common actions, then those
that change visibility or location, then deletion after a hairline. A row with a
single action shows it directly. Rows never grow a line of icon buttons.

### Selection and bulk actions: `.selection`

Checkboxes are not part of the normal list. "Select" in the toolbar opens the
same page in selection mode, where a checkbox leads each row, selected rows use
`--accent-soft`, and a bar under the list holds the count and actions. The
checkboxes belong to one form through the `form` attribute, because HTML forms
cannot nest.

### Confirmation

- **Recoverable** (move to trash, change visibility): no question. Do it, then
  show a notice, with "Undo" where the service can reverse it.
- **Irreversible** (purge, revoke a link): a confirmation page that names the
  object and the consequence, with a danger button that repeats the verb
  ("Delete permanently") and a "Cancel" link. JavaScript MAY show the same form
  in a `dialog`.

Successful `POST`s redirect with `303`, so a reload never repeats an action.

### Notice: `.notice`

One line above the content: status icon, sentence, optional action, on
`--surface` with a border. Success uses `role="status"`; errors use
`role="alert"`. It stays until the next page; there are no toasts. Its text
comes from the server's fixed messages, never from the URL.

### Search, sort and filter: `.toolbar`

A `GET` form; the query lives in the URL. Results reuse the entry list, with
each object's directory in the details line. Sorting is a set of links with the
current one marked. Active filters show as text with a link to clear them. More
than three filters go into a `details` element. Long results use "Previous" and
"Next" links, not infinite scrolling.

### File page: `.object`

Breadcrumbs, then the name as `h1`, actions, a preview, and metadata as a
two-column `dl`. The direct URL keeps serving the file itself; this page never
replaces it. Previews cover images, audio, video and escaped plain text through
native elements; other kinds show their icon and a download button. Uploaded
HTML or SVG markup is never inserted into a page. Previews MUST load from the
page's own origin: the CSP blocks storage backends that answer with a redirect.

### Data table: `.table`

For records that are not files, such as links and sessions, where columns are
compared. A real `table` with `th scope`, styled like the entry list: one
surface, hairlines, no stripes or vertical lines. Text aligns left, numbers
right, and actions come last. Files always use the entry list.

### Upload and progress: `.upload`

The upload link opens the native form without scripts or with a modifier key.
An ordinary click opens the multi-file picker. The queue appears below the
toolbar on first use. Cancel and Retry are native buttons named for the file.
The status line announces outcomes once per file. Progress uses `progress`, and
capacity uses `meter`, each with its value in text. Both take the value as an
attribute, which avoids the inline styles that the CSP blocks.

### Server overview: `.facts`

A `dl` of plain facts: version, storage backend, space used, sessions. Numbers
are text. No tiles, no gauges, and no chart unless a specification shows a
question that text cannot answer. API keys are managed only by `velad key`, so
the WebUI never offers it.

## 6. Language and data

- American English, sentence case, no exclamation marks. Existing lower-case
  footer text stays.
- Buttons name the action: "Create link", not "OK" or "Submit".
- Use the API's words: file, directory, symlink, trash, public, unlisted,
  private. Say "move to trash" for recoverable removal and "delete permanently"
  for purge.
- Errors say what happened and what to do next, without codes or internals.
- Dates use the `date` helper inside `time datetime`, in UTC. Sizes use the
  existing human format, with exact bytes in `title`.
- Long names wrap (`overflow-wrap: anywhere`) and are never cut off. Hashes MAY
  be shortened when the full value can be copied.

## 7. Technical limits

- **CSP.** No inline styles, `style` attributes, inline scripts or remote
  resources. Do not relax the policy for a visual effect. Pages with forms use
  the session policy (`form-action 'self'`); see
  [web-auth.md](../web-auth.md#browser-policies).
- **JavaScript is an enhancement.** A page MUST complete its task with scripts
  off. A script is a small same-origin ES module in `theme/assets/`, loaded
  with `asset`, only on pages that use it. No framework, dependency, bundler or
  transpiler. A control that needs a script is created by that script, so it
  never appears dead. Pages for anonymous visitors load no script.
- **State.** The server owns it. Scripts submit the same forms and use the same
  authorization, keep nothing in browser storage and never see an API key.
- **CSS.** One `style.css`, flat class selectors, no `!important`, no IDs.
  Components do not style each other's internals.
- **Accessibility.** WCAG 2.2 AA. Native elements before ARIA, landmarks and
  heading order intact, everything reachable by keyboard, usable at 200% zoom.
- **Weight.** A page needs its HTML, one stylesheet and the favicon. Anything
  more is justified in the feature's specification.

## 8. Compatibility

- Without web sign-in, anonymous index markup stays byte-for-byte identical; the
  golden fixtures in `internal/server/testdata/index/` check this. A deliberate
  change updates them in the same commit and says why.
- Template data and helpers only grow. Renaming or removing them breaks custom
  themes ([theme.md](../theme.md)).
- A new page falls back to its embedded template under a custom theme, possibly
  with that theme's own `style.css`. Its HTML MUST therefore stay readable and
  usable without the new classes.
- Existing class names and tokens keep their meaning. Add a name instead of
  changing what one means.

## 9. Extending the design

Stop at the first step that solves the problem:

1. **Leave it out.** The function already has a place, or belongs in the CLI.
2. **Reuse** a component from section 4, or implement a reserved one from
   section 5.
3. **Add a variant** as a modifier class that changes one aspect.
4. **Add a component** when no existing one can express the function and it is
   likely to be used on more than one page.

A new component or token is added to this document in the same pull request, with
its purpose, when not to use it, its class, its keyboard and narrow-screen
behavior, and how it works without JavaScript. A token also needs a role, both
color values and its contrast. When a reserved item is implemented, remove its
mark or move it to section 4.

A deliberate exception is recorded in section 11. An unrecorded difference
between the theme and this document is a defect in one of them.

## 10. Review checklist

- [ ] Uses existing tokens and components; anything new is documented here.
- [ ] At most one primary button; irreversible actions are confirmed.
- [ ] Hides what the viewer cannot do and discloses nothing about hidden objects.
- [ ] Works without JavaScript, by keyboard, and with an unstyled page.
- [ ] Checked in light and dark, at 320 px, 640 px and full width, at 200% zoom.
- [ ] Checked with a long unbroken name, an empty list and a failed request.
- [ ] No CSP change, inline style or external resource.
- [ ] Golden fixtures unchanged, or the change is explained.

## 11. Decisions and exceptions

| Date | Decision | Reason |
| --- | --- | --- |
| 2026-12-25 | The existing theme is the baseline; new functions extend it instead of starting a separate admin interface | Keeps one small set of styles and an unchanged public index |
| 2026-12-25 | JavaScript is allowed as progressive enhancement only | Upload progress, copying and drag-and-drop need it; nothing else should depend on it |
| 2026-12-25 | The sign-in field keeps its `--border` edge until `.form` is implemented, then moves to `--border-strong` | The current edge is about 1.3:1 against its surroundings, below the 3:1 required of new controls |
| 2026-12-26 | Management controls use native forms and disclosures without scripts | The stylesheet hash changes in the three anonymous fixtures |
| 2026-12-27 | The upload queue refreshes the list after uploads and pending folder reads finish | Keep scroll position and failed rows in place. An error-free upload into a virtual directory can navigate to its ordinary URL |
