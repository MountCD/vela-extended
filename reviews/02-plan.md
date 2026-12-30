# Plan 02 review

Verdict: approved through `14527fd`. The initial review of
`0367638..87bd480` found the issues below.

Independent reviewer: GPT-6.3 Astra, medium effort.

## P02-R1 [severity: medium] A move uses the old CSRF token after session renewal

- Where: `internal/index/theme/assets/upload.js:166`, `internal/index/theme/assets/drag-drop.js:71`
- Problem: Upload retry adopts the renewed form privately. A later move reads
  the token from the original bulk form and receives HTTP 403. The reviewer
  reproduced the token mismatch with both modules in memory.
- Suggestion: Keep the move token in sync with the renewed form after verifying
  the directory. Preserve the stale-response guard. Extend the second-tab
  sign-in test to move a newly uploaded row.
- Status: fixed (79ed4fd)

## P02-R2 [severity: medium] Cover the scripts-off UI contract

- Where: `docs/specs/webui-drag-drop.md:236`, `test/webui/manage.spec.js:46`
- Problem: The scripts-off test covers the native upload form. It omits
  assertions for the absence of draggable rows and the upload panel.
- Suggestion: Assert both on a populated writable page with scripts disabled.
- Status: fixed (860899e)

## P02-R3 [severity: low] Wait until the drag module is ready in the Firefox test

- Where: `test/webui/drop.spec.js:65`
- Problem: Synthetic drag events can run before the module attaches listeners.
  The sequence passed in Firefox after waiting for a draggable row.
- Suggestion: Add that readiness check before the synthetic events.
- Status: fixed (b824097)

The review used the existing Chromium, Firefox, network, refresh and MinIO
results. `git diff --check` passed.

The follow-up reproduced the rejected move in Chromium before the fix and
verified the successful move afterward. The live bulk form receives the
renewed token when the corresponding list has been fetched and is ready to
replace the old one. Each targeted Firefox case passed three times. All
62 Chromium tests, `make test` with `umask 0022`, `make lint` and
`make check-neutrality` passed. The independent reviewer verified the three
fixes and found no remaining actionable issue in the follow-up.
