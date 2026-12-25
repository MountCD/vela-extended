# Plan 07: Integration and release preparation

**Goal:** proof that all parts work together in every supported deployment,
documentation an operator can follow, and a safe upgrade path. No new features.

**Branch:** `plan/07-integration`, from `master` after plan 06.

**Specifications:** all.

## Global constraints

- Behavior changes only to fix defects found here. Each fix is its own commit with a
  regression test. A fix that needs a decision goes to "Blocked".
- Examples use reserved domains and documentation addresses
  (`make check-neutrality`).
- Publishing (tags, images, releases) is the owner's decision and not part of this
  plan.

---

## Stage 7.1: Whole-system tests

### Task 7.1.1: Deployment matrix

**Files:** `test/oidc/`, `test/e2e/`, `scripts/`

- [ ] Run one common scenario in each configuration: first sign-in with setup,
  upload 20 MiB by queue, download with a range request, share, open as recipient,
  move between spaces, trash and undo, revoke during an upload, sign out.

| Storage | Delivery | Proxy | Sign-in |
| --- | --- | --- | --- |
| filesystem | direct | none | key |
| filesystem | direct | nginx, TLS | oidc |
| filesystem | accel | nginx, TLS | oidc |
| S3 (MinIO) | proxy | nginx, TLS | oidc |
| S3 (MinIO) | redirect | nginx, TLS | oidc |

- [ ] In every configuration check: security headers exactly once, nothing internal
  leaks, private content is never cacheable, no secret or query in any log of
  `velad`, `vela-auth` or nginx.
- [ ] With redirect delivery: a personal file yields a short-lived storage URL. Check
  that its lifetime is at most the configured one and record in the
  documentation that it stays valid after a revocation until then.

- [ ] Commit: `test: accounts across storage and delivery modes`

### Task 7.1.2: Failure and concurrency

- [ ] Tests with a fixed run time below one minute each: 50 parallel sessions with
  mixed operations under the race detector; restart of `velad` and of `vela-auth`
  during uploads and sign-ins; full disk during an upload and during a commit; the
  janitor running next to moves, restores and shares; two `velad` processes on one
  data directory (server and command line).
- [ ] After each: `PRAGMA integrity_check`, `foreign_key_check`, no orphaned blob
  older than the grace period, no personal object that is not private.

- [ ] Commit: `test: concurrency and restarts with accounts`

### Task 7.1.3: Compatibility

- [ ] The CLI of `v0.11.1` against the new server in both modes: every command in the
  README of that version.
- [ ] The new CLI against a `v0.11.1` server.
- [ ] A custom theme of `v0.11.1` with the new server: anonymous, key session, account
  session, all management pages usable (plain is fine).
- [ ] Commit: `test: compatibility with v0.11.1`

**Review questions**

1. Which combination of settings that `velad` accepts at startup is not covered by any
   test?
2. Did any test need a longer deadline or a retry to pass? Why?

---

## Stage 7.2: Deployment and documentation

### Task 7.2.1: Examples

**Files:** `examples/nginx/auth.conf`, `examples/env/{auth,oidc}.env.example`,
`examples/docker/run-auth.sh`, `examples/caddy/Caddyfile`, `examples/README.md`,
`scripts/validate-examples.sh`

- [ ] nginx server for `auth.example.com`: TLS, query-free access log, `error_log
  /dev/null`, body limit 64 KiB, no caching, the same forwarding headers.
- [ ] Shared socket volume between the containers, explained: whoever can write to
  this directory controls all accounts.
- [ ] Creating the client secret, file modes, backups of **both** databases, and that
  restoring only one of them is safe: accounts missing in `vela.db` are created
  again **with a new empty space**, so the pair must be backed up together.
- [ ] `make validate-examples` covers the new files.
- [ ] Commit: `docs(examples): deploy Vela Auth`

### Task 7.2.2: Documentation

- [ ] Read all of `docs/` once as an operator and once as a contributor. Remove
  statements that are no longer true (search for "read-only", "no JavaScript", "no
  web management"). Every setting appears in `docs/configuration.md` or
  `docs/vela-auth.md` with its default; compare with the code by a small test if
  one does not exist.
- [ ] AGENTS.md: map, layering picture, commands, invariants, breaking-change rules
  for form routes (none are promised), "Do not" list.
- [ ] SECURITY.md: scope now includes `vela-auth`.
- [ ] Commit: `docs: bring references up to date with accounts`

**Review questions**

1. Follow the examples literally on a clean machine or container. Where do you have
   to guess?
2. Which sentence in the documentation promises something no test proves?

---

## Stage 7.3: Upgrade and release preparation

### Task 7.3.1: Upgrade and downgrade

- [ ] Script `scripts/test-upgrade.sh`: data directory of `v0.11.1` (created by its own
  binary) → new version → all old data and links work → `velad backup` → restore.
- [ ] Downgrade: the old binary refuses the new schema with its clear message. The
  documentation says that a downgrade needs the backup.
- [ ] Commit: `test: upgrade from v0.11.1`

### Task 7.3.2: Release checklist

- [ ] CHANGELOG: one readable section with new settings, new image, upgrade notes,
  behavior that changed for custom themes and proxies (nginx location for
  `/_vela/`).
- [ ] CI covers `make test-oidc` and `make test-webui`; the release workflow runs them
  too. Prepare building the `vela-auth` image in the release workflow, but leave it
  switched off with a comment until the owner decides about publishing.
- [ ] Run everything in the README table from a fresh clone; record results in
  progress.md.
- [ ] Commit: `docs(changelog): web management and accounts`

**Review questions**

1. What happens to an operator who upgrades without reading anything?
2. Is there any default that changed?

---

## Plan review

Beyond the README rules: check that the test suites really ran in the configurations
they name (look at logs, not only at green marks), and that the total time of CI
is acceptable (state it). Then hand over to the
[final integrity review](final-integrity-review.md).
