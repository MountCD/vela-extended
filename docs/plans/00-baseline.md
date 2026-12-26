# Plan 00: Baseline

**Goal:** a branch that builds, passes every check, and can run browser tests.
No new behavior.

**Branch:** `plan/00-baseline`, from `feat/web-write`.

**Read first:** [README](README.md), [AGENTS.md](../../AGENTS.md).

## Where we start (verified on 2026-12-25)

- Two commits named `stage 0: unfinished` belong together. `80378d4` does not
  compile on its own; `f926394` adds the six files it was missing (access,
  accounts and grants, an OIDC client, migration `0008_access.sql`, a browser
  script). With both, the branch builds and its tests pass.
- **They are reverted all the same.** The owner decided to design access and OIDC
  anew (plans 03 to 05), and the draft differs from the specifications in ways
  that cannot be patched in passing: it reduces an account to one prefix per
  request (`ForPath`); it has no root grant; sign-in sessions exist only in
  memory; `velad` does not start while the provider is down, and an outage makes
  users silently anonymous; a recipient can move files out of a foreign personal
  space; a file named `homes` can block every personal space; asking for a public
  personal file is changed silently instead of refused.
- Their parent `2f44bf1` compiles, but `internal/service` tests do not:
  `TestMoveBatchRollback` exists in `batch_atomic_test.go` and in
  `batch_move_test.go`.
- With both commits reverted and one copy removed, all tests pass. The linter
  reports 9 findings, listed in task 0.1.3.
- `master` is `v0.11.1`. The branch adds transactional batches, trash groups,
  web write handlers, an account store and `vela-auth`. Later plans rework most
  of it; do not improve it here.

---

## Stage 0.1: Green baseline

### Task 0.1.1: Remove the unfinished account integration

- [ ] `git revert --no-commit f926394 80378d4` (newest first), then one commit:
  `revert: drop the unfinished account integration`. Name both commits in the
  body and say that plans 03 to 05 replace them. Do not rebase or reset: the
  branch is published.
- [ ] `go build ./...` succeeds, and `git diff 2f44bf1 -- . ':!docs' ':!AGENTS.md'` is
  empty.
- [ ] **Data directories.** A `velad` built from `f926394` has raised its database to
  schema version 8 with tables that plan 04 defines differently under the same
  number. Such a database is refused after the revert, and would be mistaken for
  a correct one after plan 04. Tell the owner to delete development data that was
  opened with that build. Do not delete anything yourself.

The reverted commits stay in history. They MUST NOT be used as a source for plans
03 to 05; the reasons are listed above.

### Task 0.1.2: Remove the duplicate test

**File:** `internal/service/batch_atomic_test.go`

- [ ] Delete the function `TestMoveBatchRollback` from this file only. Keep the one
  in `batch_move_test.go`, and keep `TestPatchBatchRollback` here.
- [ ] `go vet ./...` succeeds; `go test -race -count=1 ./internal/service/` passes.
- [ ] Commit: `test(service): remove a duplicated rollback test`

### Task 0.1.3: Clean lint

**Files:** `internal/server/manage.go`, `internal/auth/admin.go`

- [ ] Five `ST1013` findings: use `http.StatusMethodNotAllowed`,
  `http.StatusConflict`, `http.StatusForbidden` (twice), `http.StatusSeeOther`.
- [ ] One `noctx` finding: `(&net.ListenConfig{}).Listen(context.Background(),
  "unix", path)`.
- [ ] Three `G710` findings (redirects in `manage` and `renderFolder`): annotate
  with `// #nosec G710 -- local path with escaped query and validated segments.`
  Before you do, confirm for each that the target starts with `/_vela/` or is
  `"/" + api.EscapePath(directory)` of a value that passed `api.CleanPrefix`.
- [ ] `make lint` reports 0 issues.
- [ ] Commit: `style: fix lint findings in management and auth`

### Task 0.1.4: Prove the baseline

- [ ] `make test`, `make lint`, `make check-neutrality`, `make test-e2e`,
  `make test-s3`, `make validate-examples`, `make build-auth`, `make docker-auth`.
- [ ] Compare with `master`: `git diff master -- internal/server/testdata` shows
  only different `style.css?v=` values.
- [ ] Record the results and durations in progress.md.

**Review questions**

1. Does the revert restore exactly the state of `2f44bf1` outside `docs/` and
   `AGENTS.md`?
2. Is every `#nosec` justified by the code around it?
3. With `VELA_WEB_AUTH` and `VELA_WEB_WRITE` unset, does any response differ from
   `master` apart from the stylesheet hash?

---

## Stage 0.2: Browser test harness

Later plans must show that pages work with and without scripts. This stage
builds the tool and proves it with two tests.

### Task 0.2.1: Playwright project

**Files:** create `test/webui/package.json`, `package-lock.json`,
`playwright.config.js`, `helpers.js`, `signin.spec.js`; modify `.gitignore`,
`Makefile`

Decisions:

- `@playwright/test` 1.66.1 and `@axe-core/playwright` 4.14.1, exact versions,
  lock file committed. Development tools only;
  nothing of this reaches a binary or the theme.
- Chromium only, `fullyParallel: true`, 4 workers locally, 2 in CI, 1 retry in CI
  and none locally, trace on first retry.
- Two projects: `scripts-on`, and `scripts-off` with `javaScriptEnabled: false`.
  A test chooses with a tag in its title: `@noscript` runs only in `scripts-off`,
  everything else only in `scripts-on`.
- `helpers.js` exports a fixture `velad` (one server per worker): creates a
  temporary data directory, starts `bin/velad serve` on a free port of
  127.0.0.1 with `VELA_WEB_AUTH=on`, `VELA_WEB_INSECURE_COOKIE=on`,
  `VELA_PUBLIC_URL` equal to its address, waits for `/healthz` (10 seconds), and at
  the end stops it and removes the directory. Methods:
  `key({scope, prefix})` runs `bin/velad key create` with the same data
  directory; `put(path, content, {visibility})` uploads through the REST API;
  `signIn(page, key)` uses the form. An option `env` adds variables, so later
  tests can set `VELA_WEB_WRITE=on`.
- The server's log goes to a file that is printed when a test fails.
- Ignore `test/webui/node_modules/`, `test-results/`, `playwright-report/`.
- `make test-webui`: depends on `build-server`, then in `test/webui`: `npm ci`,
  `npx playwright install chromium`, `npx playwright test`. Listed in `.PHONY` and
  `make help` with "(needs Node.js 22)".

- [ ] `signin.spec.js`, once as is and once tagged `@noscript`: a private file is
  invisible to an anonymous visitor; after sign-in it is listed with its flag;
  after sign-out it is gone.
- [ ] `make test-webui` passes twice in a row and leaves no process or directory
  behind.
- [ ] Commit: `test(webui): add a Playwright harness with a sign-in test`

### Task 0.2.2: Continuous integration

**Files:** `.github/workflows/ci.yml`, `CONTRIBUTING.md`

- [ ] New job `webui` ("browser tests"): checkout, setup-go, setup-node 22 with npm
  cache for `test/webui/package-lock.json`, `npx playwright install --with-deps
  chromium`, `make test-webui`; upload `playwright-report` as an artifact on
  failure.
- [ ] The job `test` also runs `make build-auth`.
- [ ] Add the row for `make test-webui` to the table in CONTRIBUTING.md.
- [ ] Commit: `ci: run browser tests and build vela-auth`

**Review questions**

1. Do both projects really differ in `javaScriptEnabled`? Prove it with a
   temporary page that shows different text through a script and `noscript`.
2. What happens to the server process when a test times out?
3. Does the harness listen on loopback only and avoid fixed ports?

---

## Plan review

Beyond the README rules:

- Run every check from a fresh clone.
- Confirm that nothing outside `docs/`, `test/webui/`, CI, the lint fixes and the
  removed test differs from `2f44bf1`.
- Confirm that `docs/specs/` and `docs/plans/` are complete in the branch, and that
  every relative link in them resolves.
