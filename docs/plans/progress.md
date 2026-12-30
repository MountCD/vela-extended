# Progress

The only record of state. Rules: [README](README.md).

Status: `open` → `in progress` → `review` → `changes required` → `approved`. A
stage may start only when all earlier ones are `approved`. `blocked` needs an
entry below. Sessions of the final review end with `done`.

| Stage | Status | Commits | Review |
| --- | --- | --- | --- |
| 00.1 Green baseline | approved | 08e257b–d432507 | |
| 00.2 Browser test harness | approved | 59e09a8–5042971 | [Review](../../reviews/00-2.md) |
| 00 plan review | approved | 515cfe7–499eed7 | [Review](../../reviews/00-plan.md) |
| 01.1 Authority and pipeline | approved | 573e763–cb1e0e4 | [Review](../../reviews/01-1.md) |
| 01.2 Page model and components | approved | d0bc68f–b86c2e7 | [Review](../../reviews/01-2.md) |
| 01.3 Directories and upload | approved | fac15c1–d03bff4 | [Review](../../reviews/01-3.md) |
| 01.4 Rename and move | approved | 649b9de–af6c613 | [Review](../../reviews/01-4.md) |
| 01.5 Metadata, visibility, settings | approved | 3999032–ac5a71a | [Review](../../reviews/01-5.md) |
| 01.6 Selection and trash | approved | 24ce03b–6d1167f, eed39c8, a33e86f | [Review](../../reviews/01-6.md) |
| 01.7 Browser tests and documentation | approved | 97254c7–e21970f | [Review](../../reviews/01-7.md) |
| 01 plan review | approved | 573e763–18b0268 | [Follow-up](#notes-for-later-stages) |
| 02.1 Page contract | approved | 5327865–b2d45ac | [Review](../../reviews/02-1.md) |
| 02.2 Upload queue | approved | 772134a–a73b600, bcf98d5, 49b07cd | [Review](../../reviews/02-2.md) |
| 02.3 Dropping files and folders | approved | 6a07ca6–6a60b73, 8a9257d | [Review](../../reviews/02-3.md) |
| 02.4 Dragging entries | approved | 39efba6–f6f95e9, 966b866 | [Review](../../reviews/02-4.md) |
| 02 plan review | approved | 0367638–14527fd | [Review](../../reviews/02-plan.md) |
| 03.1 Structure, configuration, database | approved | 710b02d–5a76ae3 | [Sol follow-up](#notes-for-later-stages) |
| 03.2 Accounts and sessions | approved | 92564ce–62e94f9 | [Review](../../reviews/03-2.md) |
| 03.3 Pages for sign-in and setup | approved | 4d53784–8a84cfc | [Review](../../reviews/03-3.md) |
| 03.4 OpenID Connect | approved | 47e8004–a3712b9 | [Review](../../reviews/03-4.md) |
| 03.5 Administration and image | approved | a6ceb99–e8a9826, 6c14122 | [Review](../../reviews/03-5.md) |
| 03.6 Account pages | approved | c25106f–c6937bb, 909faf6, e78feb4 | [Review](../../reviews/03-6.md) |
| 03 plan review | approved | 710b02d–6c14122 | [Review](../../reviews/03-plan.md) |
| 04.1 Access rules and database | review | 5c9defd–5f6465d, 2afa2de–2034d80, 0e16780 | [Review](../../reviews/04-1.md) |
| 04.2 Principal | open | | |
| 04.3 Personal files stay private | open | | |
| 04.4 Sign-in through Vela Auth | open | | |
| 04.5 Views and navigation | open | | |
| 04.6 Provisioning and tests | open | | |
| 04 plan review | open | | |
| 05.1 Shared spaces and grants | open | | |
| 05.2 Views with grants | open | | |
| 05.3 Moving between spaces | open | | |
| 05.4 Trash and batches | open | | |
| 05.5 Sharing by users | open | | |
| 05.6 Test stand and documentation | open | | |
| 05 plan review | open | | |
| 06.1 Storage and ceremonies | open | | |
| 06.2 Managing passkeys | open | | |
| 06.3 Signing in with a passkey | open | | |
| 06.4 Browser tests and documentation | open | | |
| 06 plan review | open | | |
| 07.1 Whole-system tests | open | | |
| 07.2 Deployment and documentation | open | | |
| 07.3 Upgrade and release preparation | open | | |
| 07 plan review | open | | |
| Final 1: preparation, access, data | open | | |
| Final 2: accounts and protocol | open | | |
| Final 3: HTTP surface | open | | |
| Final 4: browser, compatibility | open | | |
| Final 5: tests, operation | open | | |
| Final 6: seams, challenge, result | open | | |

## Blocked

None.

## Notes for later stages

- 04.1 — Review P04.1-R3 again at 0e16780. The idle cutoff now equals the
  touched session’s last activity. All four stage checks passed. Temporary
  overlays confirmed that the test detects either missing cleanup predicate,
  both incorrect boundary comparisons and skipped directory deletion.
- 04.1 follow-up. Please review P04.1-R1 through R3 again. The first account
  now checks the exact file path in trash as well as descendants. The
  embedded migrations through 0006 match release v0.11.1 (7d7880f).
  The 0007 fixture exercises group listing, restore and purge through the
  service. Temporary overlays confirmed the tests catch skipped idle session
  and directory trash deletions. On 2034d80, make test, make lint,
  make check-neutrality and make test-oidc passed.
- 04.1 passed make test, make lint, make check-neutrality and make test-oidc.
  Migration 0008 adds separate tables for live and trashed directories. The
  migration test uses the embedded schema through 0007. Group aggregation
  across both member types belongs to 04.5. Account creation checks the
  configured homes root again in the transaction because another process
  may have claimed it after startup. The serve entry point passes the
  configured prefix and checks it before initializing the signing key.
  The root is claimed only on first provisioning. Stage 04.3 must enforce
  privacy on all transports before account sign-in is enabled.
- 04.1.1 uses string fields Kind, Prefix and Label for Location. The owner
  approved separate directory tables and repository methods for 04.1.2.
  See ACC 2 and task 4.1.2 for the contract.

Newest first: `stage — note`.

- 03 plan review. [P03.5-R1](../../reviews/03-5.md) was fixed in 6c14122.
  The production images passed OIDC on fresh volumes and cleanup after
  SIGINT. Existing volumes retain their permissions. The review also covered
  MinIO, 27 Chromium tests and 20 crash recovery cycles.

- 04–05 specification. The owner approved the saved-directory contract in
  `15faa0b` through `5a1a4d6` after the final Astra Low follow-up found no
  remaining issues. Implement persistence and navigation in plan 04, then
  grant editing in plan 05. This approval covers the specification.

- 03.5–03.6 review follow-up. The joint review found no P0 or P1 issues.
  CLI, admin socket error responses, canonical directory responses and
  independent rate limits gained coverage in `909faf6`. Sol Medium found
  no P0–P2 issues in that follow-up. Its two optional test improvements
  landed in `e78feb4`, with focused race tests, lint and neutrality passing.

- 03.6 implementation. The owner authorized implementing 03.6 while the
  03.5 production-image verification is blocked. Account pages support
  credential changes, session listing and revocation, and sign-out without
  scripts. Browser revocation revalidates the caller and target in the write
  transaction. Host builds, the full Go race suite, both Chromium account
  scenarios and the OIDC flow against a local Vela Auth process passed. The
  production-image verification remains pending.

- 03.5 implementation. The admin socket has guarded stale-file recovery,
  structured responses, issuer metadata, and live full-session counts.
  Directory lookups share IP throttling with authentication. The CLI renders
  human-readable UTC output. The local stand and OIDC CI job are configured.
  The Go race suite, targeted admin and CLI tests, neutrality, lint, ShellCheck and
  the container runtime scenario with locally built binaries passed. Test
  containers, network and volumes were removed.

- 03.4 implementation. Vela Auth uses Zitadel OIDC v3.56.0 and advertises
  the library's `client_id` and `c_hash` claims. The server rotates
  signing keys and persists its encryption key. The callback checks the
  browser binding and a live full session before code issuance. SQLite
  stores a repeated-use marker until the request is cleaned up, preventing
  later token issuance for that request. The full Go race suite, lint,
  neutrality check, targeted protocol and storage tests, and the Chromium
  setup scenario without JavaScript passed. The protocol test validates
  issued tokens independently with go-oidc v3.22.0.

- 03.3 implementation: Browser forms check origin, body size, and CSRF in
  that order. Missing or invalid browser bindings share the expired-request
  page. A late authorization request failure preserves the new local session.
  A minimal authenticated account page completes standalone sign-in. The
  OIDC callback is wired in 03.4. The Go race suite, lint, neutrality checks,
  all 26 Chromium tests, and nginx E2E passed. Example validation passed with
  nginx:1.30-alpine and Caddy 2.10.2 after Docker ran out of space unpacking
  nginx:stable.

- 03.2 implementation: Sign-in checks both limiter buckets before verification.
  A successful sign-in refreshes an older supported password hash in the
  session transaction. Setup consumes all setup sessions and returns a full
  one. Resolution updates full-session activity at most hourly. Password
  changes retain the current session ID and rotate its token. Credential
  writes recheck the session and generation after hashing. Username changes
  preserve sessions and generation, including case-only changes. Full test
  suite, lint, and neutrality checks passed.

- 03.2 setup expiry: The owner confirmed AUTH 6. Setup expires at the
  earlier of ten minutes and temporary-password expiry. After password
  expiry an administrator must reset it.

- 03.1 Sol Medium follow-up: Backups use the same absolute destination
  for file creation and SQLite. Origin validation accepts ASCII DNS names
  and standard IP literals. Healthcheck uses the configured loopback IP.
  Sol Medium confirmed closure on Linux. The literal filename regression
  is Linux-compatible and skipped on Windows, where that filename is invalid.
  The Go race suite, lint, and neutrality checks passed.

- 03.1 review follow-up: Origin checks compare canonical IP literals and
  validate explicit ports. Backup opens an existing source read-only and
  uses the shared SQLite connection settings. Tests cover a missing source,
  restoration, and the connection settings after reconnecting. Passed the
  full Go race suite, lint, and neutrality checks.

- 03.1 implementation: The branch starts from the Plan 01 merge, as specified
  in Plan 03. The three implementation commits split the account server and
  client, add validated settings and commands, and install the embedded auth
  schema on a new database. An existing draft schema is refused without
  migrating it. Tests check WAL, FULL synchronization, foreign keys and
  busy timeout on reopened connections, file permissions, cascading session
  revocation, exact cleanup boundaries, and opening the database from
  a second process. Passed `make test` with `umask 0022`, `make lint`,
  `make check-neutrality`, `go build ./...`, `go vet ./...` and
  `make build-auth`. The owner confirmed that the OIDC integration check
  becomes mandatory when task 03.5.3 introduces it.

- 02.4 follow-up: List refresh waits while an internal drag is active.
  Canceling the drag wakes a deferred refresh, while accepting the drop
  submits the Move form. Two native Chromium regressions failed before the
  fix and passed three times each afterward. The full 62-test browser suite
  passed with one worker and one retry. An existing upload interception
  test passed on retry. `make test` with `umask 0022`, `make lint`, and
  `make check-neutrality` passed.

- 02.4: The original drag test was restored and failed on the absent
  `draggable` attribute before implementation. Its assertions still run in
  `drag.spec.js`. Internal drags submit a native form to the existing Move
  handler. They use server-provided paths and keep the ordinary Move form
  available for keyboard and touch. The synthetic cross-window test checks
  that a destination without local drag state ignores the move payload.
  The full Chromium run passed all 60 tests on retry. In the first run,
  one existing upload test's Playwright route did not intercept its requests.
  That test then passed three isolated runs. `make test` with `umask 0022`,
  `make lint`, and `make check-neutrality` also passed.

- 02.3 follow-up: The drop module defers list refresh while it reads accepted
  drops, including when a refresh fetch is already in flight. A notes-only
  drop keeps its note visible on the virtual page. All 51 browser tests passed
  before the switch to `CustomEvent`. Both refresh regression tests passed
  again after the switch, along with `make test` with `umask 0022`,
  `make lint`, and `make check-neutrality`.

- 02.3: External drags reuse the existing `.drop-target` style. The walker
  snapshots all browser entries before awaiting any reads. It counts files
  across the entire drop and sends no files if either limit is exceeded.
  An unreadable entry supplies the name for a final queue row and is never
  submitted. The server rejects invalid directory names, including backslashes
  and control characters. Queue paths are relative to the current directory,
  including `../` for ancestor targets. The internal drag state belongs to
  02.4. Passed all 49 browser tests, `make test` with `umask 0022`,
  `make lint`, and `make check-neutrality`.

- 02.2: The picker and drop handlers share the vela:upload event.
  The queue reads the CSRF field on each attempt. A 413 with a
  too_large result uses the server's final message. The summary
  announces the last completed file. The refresh discards stale
  responses if more uploads start and includes the empty notice
  alongside the parent row when present. The saving test dispatches
  a progress event because Playwright holds the request before the
  browser sends the body. Passed make test, make lint, make
  check-neutrality and make test-webui.

- 02.1: The current directory is a breadcrumb link, so it carries
  data-drop when writable. ParentPrefix supplies the unescaped target
  even for virtual directories. The template loads each module with
  its own asset hash. The old drag-drop.js sketch was removed early
  because its imports bypassed those hashes and its target lookup
  depended on data-prefix. Stage 02.3 starts with an empty module.
  Stage 02.2 must initialize upload.js directly. The selection module
  reads the current boxes on every change and vela:list. Passed make
  test, make lint, make check-neutrality and all 27 browser tests.

- 01 plan review approved — Follow-up closed P01-R1 through P01-R4 in
  12d6a29, 279c08c, 247fd69 and 05df48d. Browser regressions in 18b0268
  cover stale visibility forms, scoped edits and directory settings retries.
  Passed `make test` with `GOMAXPROCS=4`, `make lint`, `make check-neutrality`
  and all 25 WebUI tests. The follow-up did not run Docker E2E, S3,
  legacy CLI compatibility, REST response comparisons, the full race
  scenario matrix or D1–D12 mutation checks.

- 01.7 approved — Browser tests use Chromium without scripts for management flows
  and a script-enabled project for axe. The six viewport and theme combinations
  cover normal, selection and virtual indexes, forms, picker and trash.
- 01.6 approved — Follow-up review closed P01.6-R1 in a33e86f.
  The owner confirmed that a move selection can open its form before
  checking existence. The transaction validates submitted paths. Immediate
  trash actions validate on dispatch. Missing paths are identified for web
  selections with multiple entries. Directory metadata applies to descendants.
  Trash group lookups check every remaining member. When the original parent
  lies outside the prefix, the listing and redirect use the key prefix.

- 01.5 approved — Follow-up review closed both findings. Metadata normalizes
  line endings before validation, including at the 4096-character limit.
  Visibility checks a digest of selected IDs inside the write transaction.
  A changed selection returns 412 and refreshes the form. Passed make test,
  make lint, make check-neutrality and all six make test-webui tests.

- 01.5 — Metadata compares normalized tags and UTC minutes. RFC3339
  submissions remain accepted. The field error test checks textarea attributes
  too. Visibility uses the service selection for count and common visibility
  and checks ID and revision for a single file. Root settings submit an empty
  path. Passed make test, make lint, make check-neutrality and all six
  make test-webui tests.

- 01.4 approved — All five findings are closed through af6c613.
  The follow-up review confirmed R4 and R5. Directory rename checks
  stored children, including expired files and broken links. The scoped
  HTTP test compares both 409 responses before and after target deletion.
  A second service uploads a child just before Update. Passed make test,
  make lint, make check-neutrality and all six make test-webui tests.

- 01.4 follow-up — P01.4-R1 through R3 fixed. Please recheck these three
  findings. Directory renames now check the destination inside the write
  transaction. Unchanged names use a read-only version check. Valid paths
  are normalized before comparison. Passed make test, make lint, make
  check-neutrality and make test-webui, including Enter in Chromium with
  scripts on and off.

- 01.4 — Rename uses MoveBatch with ID and revision for files and
  symlinks. The name check reuses directory creation's conflict messages.
  The picker opens at the source parent. Its breadcrumbs stop at the key
  prefix. Browsing retains the submitted paths without resolving them,
  including the large form fixture. On submission CountSelection checks
  the selection and MoveBatch resolves the sources again in the transaction.
  A typed destination takes precedence over at. A browse button takes
  precedence over go. Both the picker and the write check directory access.
  The HTTP tests cover stale forms, 1000 selections, rollback, policies
  and signed links. Passed make test, make lint, make check-neutrality
  and make test-webui (four existing sign-in and selection tests).

- 01.3 approved — All three findings are closed through d03bff4.
  Ancestors outside the key prefix keep ordinary links. JSON 413 returns
  the error and all processed results. Upload counts require decimal digits.
  All stage checks passed and the reviewer reran the targeted race tests.

- 01.3 — Initial review. On f0303f4, make test, make lint, make
  check-neutrality, make test-webui, make test-e2e, make validate-examples
  and make test-s3 passed. The nginx upload test reproduced a 413 before
  the proxy fix. It now checks a 5 MiB private upload, delivery, headers
  and logs. Check the filename before issuing a download because the path
  legitimately appears in the access log on GET.
  Virtual directories use IndexFor until the nearest ancestor with content.
  A file with the same name leaves the virtual page empty but blocks creation.
  Directory creation checks Stat and IndexFor and stores no directory row.
  The upload form uses the hidden directory and omits apply. JSON request
  failures use the error envelope, including too_large at 413. HTML shows
  the per-file table on an oversized upload. The existing inaccessible
  ancestor rule still hides HTML conflicts with a themed 404.
  Multipart filenames use Part.FileName. The service handles limits,
  hashing, storage and cleanup. The tests cover early termination, the
  committed first file on interruption, and cleanup on revocation.
  The local tag 01.2-approved marks the preceding approval at 179a142.

- 01.2 approved — All three findings are closed through b86c2e7.
  The draft keeps its revision after validation errors. A 412 shows the
  current stored values and revision. The form links validation errors
  to fields and focuses the first invalid input. Button variants and
  native control sizes were checked in Chromium. All stage checks passed.
  In 01.6, check the combined tag limit when adding tags to a selection.

- 01.2 — Initial review. On clean commit 1236b1f, `make test`,
  `make lint`, `make check-neutrality` and `make test-webui` passed.
  The original drag test failed when the script was removed. The owner approved
  moving it to 02.4.1. The original assertions are now in
  [drag.spec.js](../../test/webui/drag.spec.js). Task 02.4.1
  restored Playwright discovery by renaming the deferred test. The four
  active browser tests passed with scripts enabled and disabled.
  The only difference in the three anonymous fixtures is the CSS hash.
  The title still compares the display path with "/" for the root title.
  Permission checks use server-provided actions. Directory rows omit file
  actions and file rows omit directory settings. The shared menu receives
  the CSRF token through the row. Hidden inputs keep server values and 412
  responses show current values. The compatibility test uses the release
  template from 7d7880f. Contrast on the surface in light and dark schemes
  respectively is 5.46 and 7.59 for danger, 5.94 and 10.85 for warning,
  6.11 and 10.07 for success.

- 01.1 approved — All seven findings are closed through cb1e0e4.
  Successful web uploads return the stored NFC path. The fixes bring forward the
  per-file results table, trash navigation and Select all link. Keep
  those behaviors when changing templates. Drag moves now post to move,
  while bulk opens the selection form. Directory permission checks use
  CheckDirectoryWrite without loading the public subtree.

- 01.1 — Based on master merge 57f4107 (PR #2). All five tasks are ready
  for independent review. At 22c3a09, build, vet, test, lint, check-neutrality,
  test-webui, test-e2e, validate-examples and test-s3 passed on a clean tree.
  The first S3 run overlapped a test edit and was superseded by the clean run.
  The authority tests change the SQLite key immediately before Update and
  use data_version on that same connection to detect unintended commits.
  Call sites in manage.go followed the new service signatures. public.go
  dispatches exact management paths even with writes off so denied POSTs
  receive the themed 404 before method checks. TestWebManagement now posts
  to directory/new. The old directory POST is covered as 405. The existing
  toolbar's GET with new=1 still opens the form until 01.3 switches the link.
  No templates changed. Later stages must wire identity fields into the forms,
  complete per-file upload responses and add trash navigation. Unknown errors
  log the request ID and error type to avoid logging submitted paths.

- 00 plan review — Approved after independent verification of 499eed7.
  Custom theme overrides work with web writes off. Embedded management
  scripts still require both switches. All fresh clone checks passed.

- 00.2 review — The worker strips inherited VELA_* settings and forces
  filesystem storage after applying fixture options. Both browser tests failed
  before the fix and passed afterward with VELA_STORAGE=r2, empty R2 credentials
  and VELA_ROOT_INDEX=off. CI now exercises this case. The regular browser
  run, test, lint and check-neutrality also passed.

- 00.2 — Passed test, lint, check-neutrality, build-auth and two consecutive
  test-webui runs. Local Node.js was 26.15.1. Checked the workflow YAML locally.
  CI uses Node.js 22. Chromium downloads needed retries. A temporary HTTP page
  displayed the script text in scripts-on and the noscript text in scripts-off.
  Each worker reserves a loopback port and releases it before starting velad.
  The fixture uses unique key names and creates an rw key for uploads. On a
  forced timeout it printed the log, stopped velad and removed the data directory.
  Teardown sends SIGTERM and allows five seconds before SIGKILL.

- 00.1 review follow-up (P00.1-R1) — Gate the management scripts on both
  web sign-in and web writes. The regression test covers the default,
  sign-in-only, and web-write configurations. `make check-neutrality` passed.
  Follow-up runs of `make test`,
  `make lint`, and `make test-s3` were blocked by the unavailable Go toolchain.
  The workspace proxy was unreachable during toolchain download checks.

- 00.1 — Build and vet passed. The revert matches 2f44bf1 outside docs
  and AGENTS.md. Only CSS versions differ in server fixtures against master.
  Passed: test (60.3 s), lint (37.5 s), check-neutrality (0.9 s),
  build-auth (5.3 s), test-e2e (301.0 s), validate-examples (812.1 s),
  docker-auth (1288.8 s), test-s3 (126.3 s on retry after a Go proxy EOF).
  Docker checks used rootless Docker and included image downloads.
  Docker warned about VELA_AUTH_DB and VELA_AUTH_SOCKET, both filesystem paths.
  Both folderURL redirects use the fixed /_vela/
  prefix and escaped queries. The other redirects use validated directories.

- plans — `80378d4` and `f926394` ("stage 0: unfinished") are reverted together in
  plan 00, on purpose, although they build. Databases opened with that build have
  a conflicting schema version 8 and must not be reused.
