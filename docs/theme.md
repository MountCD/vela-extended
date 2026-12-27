# Public index theme contract

[`internal/index`](../internal/index/index.go) embeds the default theme and loads
optional overrides from `VELA_THEME_DIR`. A partial override falls back to the
embedded version of each missing file. Assets with new names can also be added.
Files are loaded and templates parsed and sample-rendered before startup;
invalid templates or missing assets fail startup. Changes require a restart.

```
theme/
├── layout.html
├── index.html
├── error.html
├── login.html
├── manage.html
└── assets/
    ├── style.css
    ├── favicon.svg
    ├── favicon.ico
    ├── selection.js
    ├── upload.js
    └── drag-drop.js
```

Mount overrides read-only at a container path and set `VELA_THEME_DIR` to that
path. `layout.html` defines `layout`; `index.html`, `error.html`, and
`login.html` and `manage.html` each define `content`. They are parsed separately with the shared
layout. The embedded
layout also offers a `title` block. Templates use Go `html/template` escaping;
object names and metadata remain untrusted text.

## Template data

The authoritative types are in [`internal/index/page.go`](../internal/index/page.go).
Field names are an extension contract: renaming/removing fields breaks custom
themes. HTML and directory `?format=json` use the same public `Page` data.
JSON fields use the struct's snake_case tags; Go templates use exported names.

| Page field | Type | Meaning |
| --- | --- | --- |
| `Site` | `Site` | Configured title and public origin |
| `Title`, `Description` | `string` | Own policy metadata; title falls back to directory name or site title |
| `NoIndex` | `bool` | Layout must emit the robots meta tag when true |
| `RootDisabled` | `bool` | Suppress navigation links to a disabled root |
| `PolicyCounts` | `bool` | Use visible-entry labels for counts when rules exist |
| `CustomTitle` | `bool` | Distinguishes an explicit title from the fallback |
| `Path` | `string` | Current root-relative directory path, including trailing `/` |
| `Breadcrumbs` | `[]Crumb` | Root through current directory |
| `Dirs` | `[]Dir` | Visible child directories with enabled, nonempty indexes |
| `Files` | `[]File` | Public, unexpired files in this directory |
| `Parent` | `string` | Root-relative parent URL; empty at root or when the parent index is disabled |
| `GeneratedAt` | `time.Time` | UTC render time |
| `Version` | `string` | Server build version |
| `Session` | `*Session` | Signed-in [web session](web-auth.md); nil for anonymous visitors |
| `SignInURL` | `string` | Sign-in link when web sign-in is enabled and the visitor is anonymous; empty otherwise |

Nested fields:

- `Site`: `Title`, `URL` (strings).
- `Crumb`: `Name`, `URL` (strings). An empty URL must render text, not a link.
- `Dir`: `Name`, `URL`, `Title`, `Description` (strings), `Count` (int, visible
  files plus child directories on its page; legacy subtree file count without
  rules), `UpdatedAt` (latest reachable visible object, UTC `time.Time`),
  `Flags` (`[]string`: `hidden`, `no-index`).
- `File`: `Name`, `URL`, `Title`, `Description`, `HumanSize`, `ContentType`,
  `Kind` (strings); `Tags` (`[]string`), `Size` (int64 bytes), `UpdatedAt`
  (UTC `time.Time`), `Flags` (`[]string`: `symlink`, `private`, `unlisted`).
- `Session`: `Prefix` (the key's directory prefix, empty with full access),
  `Full` (bool, the key has no prefix), `SignOutURL` (the action of the
  sign-out form).

Directory and file URLs are escaped per segment and root-relative. Rows sort
naturally, case-insensitively, with numeric runs compared by value. `Kind` selects
styling/icons: image, video, audio, pdf, archive, code, text, document, spreadsheet,
presentation, font, or file. Templates receive private and unlisted objects
only when the request carries a valid web session, and then only those the
session's key can see; anonymous pages never contain them. Templates never
receive API keys, session IDs, signatures, or blob identifiers.

`Flags` are always empty for anonymous visitors. On signed-in pages they mark
what anonymous visitors cannot find: private and unlisted files, hidden
directories, and directories whose index is disabled, plus `symlink` on
symlinks, which anonymous visitors see as plain files. Public regular files
have no flag. Unknown flags render nothing, so themes may ignore them.

The HTML-only `Can` field on `Page`, `Dir` and `File` contains server-provided
`Actions`. Check `Open`, `Download`, `Rename`, `Move`, `Trash`, `EditMetadata`,
`EditVisibility`, `EditDirectory`, `Upload`, `NewDirectory`, `Select`, `Drop`
and `Share` individually. A read-only session has no actions. The server
validates every request independently of the template.

`manage.html` receives `ManagePage`, which embeds `Page`. It falls back to the
embedded template when omitted. `Action` is relative to `/_vela/`, `Submit`
is the button label and `Cancel` is a local URL. Post `Session.CSRF` as `csrf`,
`Target` as `path` and each item in `Entries` as `selected`. `Error` and
`Info` carry the form message and facts. `Fields` contains `Name`, `Label`,
`Type`, `Value`, `Options`, `Hint`, `Error`, `Required`, `Autofocus` and
`MaxLength`. Each option has `Value`, `Label` and `Hint`. `Picker`, `Trash`
and `Results` carry destination choices, trash groups and upload outcomes.

Startup checks render the index with write controls and selection enabled
in separate passes. They also render a management form with an error and
all eight field types.

Error pages receive `ErrorPage`: `Site`, `Status` (int), `Title`, `Message`
(strings), `GeneratedAt` (UTC `time.Time`), `Version` (string), `Session`, and
`SignInURL`. `NoIndex` and `RootDisabled` are also available to the shared
layout and default false on error pages. The sign-in page receives
`LoginPage`: `Site`, `Title` ("Sign in"), `Action` (form target), `Error`
(message of a failed attempt), `NoIndex` (true), `RootDisabled`,
`GeneratedAt`, `Version`, `Session`, and `SignInURL`: every field Page and
ErrorPage share, so an existing layout also renders the sign-in page. Its form must post a single `key` field to
`Action`. The shared layout must work with Page, ErrorPage, LoginPage, and ManagePage;
page-specific fields belong in their individual content/title templates.

## Helpers and browser constraints

| Helper | Result |
| --- | --- |
| `asset "style.css"` | `/_vela/assets/` URL with a 12-character content-hash query; unknown assets fail |
| `icon "pdf"` | Trusted built-in SVG for a kind or navigation icon |
| `flagIcon "private"` | Visibility indicator: focusable icon with `data-tip` and `aria-label`; unknown flags render nothing |
| `date .UpdatedAt` | UTC `YYYY-MM-DD HH:MM`; empty for zero time |
| `iso .UpdatedAt` | UTC RFC 3339 string |

Use external theme CSS and `asset` URLs for cache invalidation. Versioned asset
requests may be cached for a year; unversioned requests use a shorter lifetime.
The index/error Content-Security-Policy restricts default resources and styles
to the same origin and permits data images. It blocks inline scripts/styles,
forms, base URL overrides, and framing; same-origin script files are allowed
by the default resource policy. The sign-in page and every page rendered for
a signed-in session use the same policy with only `form-action 'self'`, which
the sign-in and sign-out forms need. Indicator tooltips are therefore drawn by
CSS from `data-tip` on hover and focus; `title` is not used.
Customization does not relax this policy; uploaded object content follows its
own delivery rules. `/favicon.ico` serves the corresponding theme asset.

The default footer shows `SignInURL` as a plain link, or the session prefix (or
"full access") with a sign-out button: a `POST` form to `Session.SignOutURL`.
Indicators follow the name outside its link, because a link must not contain
focusable elements. Custom themes opt in with `{{range .Flags}}{{flagIcon .}}{{end}}`
and a footer like the default; themes without these calls keep working.
Without web sign-in, anonymous markup is byte-for-byte unchanged.

## Drag and drop

Load the default scripts as separate modules using the `asset` helper. Load
`selection.js` for writable selection views, `upload.js` when `Page.Can.Upload`,
and `drag-drop.js` when `Page.Can.Drop` or `Page.Can.Upload`. Custom themes can
replace any module independently by overriding its asset file. Keep the
native Upload and Move forms available with scripts disabled.

| Element | Attributes used by the modules |
| --- | --- |
| `form#bulk` | `data-directory` for the raw current prefix, `data-visibility` for the upload default, and `data-max-bytes` for the upload limit. The `csrf` field holds the form token |
| Movable `.entry` | `data-path` when `Can.Move`, with a trailing slash for directories. The script adds `draggable` |
| Directory row, parent row or breadcrumb | `data-drop` when the corresponding `Can.Drop` allows it. The value is the raw target prefix, empty at root |
| Upload link | `data-upload` on the link to the native upload form |

Keep `.entries` or `.empty` directly inside `main` so the uploader can replace
the listing and the drop handler can highlight the default target. Use the
server-provided prefixes in these attributes.

The modules communicate with `CustomEvent` on `document`.

| Event | Detail and behavior |
| --- | --- |
| `vela:upload` | `{files: [{file, directory}], notes: [string]}`. The picker and drop handler submit entries to the queue |
| `vela:before-list-refresh` | Cancelable. The drop handler cancels it while accepted folders are being read or an internal drag is active |
| `vela:drag-canceled` | Emitted when an internal drag ends without submitting a move. The upload queue can resume a deferred refresh |
| `vela:list` | Emitted after a replacement list is installed so selection and draggable rows can be initialized again |

See the [drag-and-drop specification](specs/webui-drag-drop.md) for the full
event and form contract.

Reference templates live in [`internal/index/theme/`](../internal/index/theme/).
Rendering, escaping, partial overrides, and startup checks are covered by
[`index_test.go`](../internal/index/index_test.go).

## Directory policy compatibility

**Breaking for custom themes:** breadcrumb URLs can now be empty. Render the
name as plain text in that case, and suppress `Parent` when empty. `Parent`
remains the existing string; do not assume a `Parent.URL` object. When
`NoIndex` is true, `layout.html` must include:

```html
<meta name="robots" content="noindex, nofollow">
```

`Title` and `Description` are plain text escaped by html/template. Directory
rows also expose their own title/description. Keep raw directory names for
navigation, and respect `RootDisabled` for brand/root links. The default theme
preserves legacy rendering byte-for-byte when no policies are stored.
