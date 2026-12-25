# Progress

The only record of state. Rules: [README](README.md).

Status: `open` → `in progress` → `review` → `changes required` → `approved`. A
stage may start only when all earlier ones are `approved`. `blocked` needs an
entry below. Sessions of the final review end with `done`.

| Stage | Status | Commits | Review |
| --- | --- | --- | --- |
| 00.1 Green baseline | review | 08e257b–d432507 | |
| 00.2 Browser test harness | open | | |
| 00 plan review | open | | |
| 01.1 Authority and pipeline | open | | |
| 01.2 Page model and components | open | | |
| 01.3 Directories and upload | open | | |
| 01.4 Rename and move | open | | |
| 01.5 Metadata, visibility, settings | open | | |
| 01.6 Selection and trash | open | | |
| 01.7 Browser tests and documentation | open | | |
| 01 plan review | open | | |
| 02.1 Page contract | open | | |
| 02.2 Upload queue | open | | |
| 02.3 Dropping files and folders | open | | |
| 02.4 Dragging entries | open | | |
| 02 plan review | open | | |
| 03.1 Structure, configuration, database | open | | |
| 03.2 Accounts and sessions | open | | |
| 03.3 Pages for sign-in and setup | open | | |
| 03.4 OpenID Connect | open | | |
| 03.5 Administration and image | open | | |
| 03.6 Account pages | open | | |
| 03 plan review | open | | |
| 04.1 Access rules and database | open | | |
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

Newest first: `stage — note`.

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
