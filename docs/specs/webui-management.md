# Web management contract

Status: implementation target. The deployment defaults remain read-only.
The [design rules](webui-design.md) govern all pages. The existing sign-in
contract applies to deployments without web writes.

## Authority

VELA_WEB_WRITE (off, --web-write) requires VELA_WEB_AUTH. Each request
resolves the session and current key. Only rw and admin may mutate paths
within their prefix. Root policy edits require unrestricted admin. The
service checks authority independently of the template. The session view
carries Write and CSRF, and each row exposes actions allowed for its path.
Use the same path checks for source, destination, descendants and symlink
targets. Treat unavailable objects as missing. Keep REST Bearer-only.

Use same-origin POST with a session-bound CSRF value in the form or request
header. Validate before reading file bodies. Keep session responses private,
no-store. Preserve the upload sandbox, cookie isolation, query-free logs and
the existing anonymous pages. Revalidate authority at transaction time for
long operations. Redirect completed HTML writes with 303 to a validated local
path. Render fixed notices and field errors with the submitted nonsecret values.

## HTTP and templates

All paths below start with /_vela/. GET renders forms or lists. POST performs
the action. The forms work without scripts. Use path for the subject, directory
for the destination, name for a new basename, csrf for the form token and
repeated selected paths for a selection. Use the existing API field names for
metadata and policies. Carry object identity and revision to detect stale edits.

| Route | Methods | Contract |
| --- | --- | --- |
| directory | GET | Open a validated virtual folder, including an empty prefix |
| upload | GET, POST | Stream multipart file parts, one create-only operation per file |
| rename, move | GET, POST | Rename in place or move to a directory, preserving IDs and subtree policies |
| metadata, visibility | GET, POST | Patch selected fields or set visibility recursively |
| directory/edit | GET, POST | Edit the directory's own policy with revision checks |
| bulk | POST | Select all, prepare an action or commit a selection |
| trash | GET | List accessible groups and legacy singletons |
| trash/delete | POST | Trash a selection and offer Undo |
| trash/restore | GET, POST | Restore all remaining members, optionally under a new base |

New directory opens the virtual folder immediately. Its URL supports reload,
nested creation, upload and move. Use the ordinary directory URL once there
is live content. Empty folders require no stored marker.

Use service.Upload with IfNoneMatch and the configured upload limit per file.
Show the default visibility and individual results for partial failures.
For Accept application/json return per-file results with name, success and
safe error text. Metadata uses ObjectPatch, including tags, expiry, disposition,
title, description and content type. Symlinks inherit content type. Directory
visibility applies to current contents and shows the affected count first.

## Transactions

Use one store update per batch. Resolve and deduplicate paths, validate all
preconditions and conflicts, then apply changes or roll back the entire batch.
Move preserves IDs and rules. Metadata changes only explicitly selected fields.
Support add, remove and replace for tags. Trash stores group ID, operation kind
and original base with each member. Restore preserves relative paths and IDs.
Legacy rows remain singletons. After CLI restore or janitor cleanup, restore
the remaining members together. Require access to every member before showing
a group. Preserve directory policies through trash and restore.

## Drag and drop

Load selection.js, drag-drop.js and upload.js through asset only on writable
pages. Use the same forms and authorization. Resolve internal drags from the
current page, taking the entire selection only when the source is selected.
Accept folders, parent and crumbs as destinations. Reject self and descendants.
Local files can also target the list, including an empty folder. Highlight
eligible destinations. Use up to three concurrent XHR uploads with native
progress, cancel and retry. Mark success after server confirmation and refresh
the list while retaining failures. Keep keyboard and touch form alternatives.

## Verification

Run make test, make lint and make check-neutrality per change. Exercise both
storage backends, direct and accel delivery, proxies and custom themes.
Check anonymous golden fixtures, key scopes, prefix boundaries, revoked
sessions, cross-origin submissions, stale revisions, conflicts and rollback.
Test empty folders, grouped recovery and partial uploads with scripts off.
Test both drag sources, cancellation and retry with scripts on. Cover light
and dark, 320 and 640 px, desktop, 200% zoom and keyboard navigation.
