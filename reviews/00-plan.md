# Review 00 (515cfe7..499eed7)
Verdict: approved

## P00.plan-R1 [severity: medium] Custom theme scripts return 404 after upgrade
- Where: internal/server/public.go:219–225, internal/index/index.go:164–174
- Problem: The fix in 66c7c94 checks the asset name after custom files have replaced embedded files. With both web switches unset, an existing theme loses three previously valid URLs. This violates the default behavior requirement in 0.1 and the override contract in docs/theme.md:3–5.
- Reproduction: In temporary exports of master (7d7880f) and ab2650a, load a theme with four files containing the bytes `custom` under assets/. Pass that theme to server.New with zero Options and GET each URL through Handler using httptest. Results appear below.
- Suggestion: Preserve asset origin when loading the theme and apply the switch check only to embedded management modules. Cover custom files with both switches off and with sign-in only. Retain the embedded asset tests including the normalized path.
- Status: fixed (499eed7)

| GET under /_vela/assets/ | master | ab2650a |
| --- | --- | --- |
| upload.js | 200 custom | 404 |
| selection.js | 200 custom | 404 |
| drag-drop.js | 200 custom | 404 |
| other.js | 200 custom | 200 custom |

## Baseline and scope

- 08e257b names both reverted commits and replacement plans. Its diff against 2f44bf1 is empty outside docs and AGENTS.md. No Go dependency changes remain. Development databases opened by f926394 must stay out of use because of the version 8 collision.
- internal/service/batch_atomic_test.go:11 retains the patch rollback test and batch_move_test.go:10 retains move rollback. Only the duplicate was removed.
- internal/auth/admin.go:70 uses ListenConfig. internal/server/manage.go:52,77,130,135,376,407,449 uses named statuses. All four G710 annotations have local targets. Lines 77 and 130 use the fixed prefix and QueryEscape at 146–148. Lines 160 and 449 use escaped directories validated at 104 and 410. The first bulk redirect precedes validation but only puts input in an escaped query value.
- All three index fixtures differ from master only in the stylesheet hash. The extra production change since 2f44bf1 is the management asset gate and its test at internal/server/delivery_test.go:152–178. Disabling the gate in a disposable copy made TestManagementAssets fail (200 instead of 404). Restoring it passed. The test only loads the embedded theme.
- Other changes outside docs and the listed Go files are the harness, workflow, Makefile, ignore rules, contributor instructions, AGENTS.md and the stage review. All eight numbered plans, final review, progress, README and six focused specifications are present. All 71 relative Markdown links resolve, including three heading fragments.

## Browser harness

- test/webui/package.json:4–6 and package-lock.json:7–9 pin development dependencies. playwright.config.js:4–12 separates tagged tests and configures Chromium, workers, retries and traces. signin.spec.js:3–16 checks anonymous absence, the signed-in private flag and absence after logout.
- helpers.js:15–34 reserves then releases an ephemeral IPv4 loopback port and polls health for ten seconds. Lines 37–97 isolate storage, create keys, upload through REST and sign in through the form. Lines 99–115 print logs on failure and stop the worker server before removing its directory.
- Makefile:26,69–70, .gitignore:26–28 and CONTRIBUTING.md:37 cover local use. .github/workflows/ci.yml:61–92 builds auth and defines the Node 22 browser job with deployment settings, npm cache, Chromium dependencies and failure artifacts.
- A temporary page rendered enabled from script and disabled from noscript in the respective projects. With inherited VELA_STORAGE=r2 and VELA_ROOT_INDEX=off both sign-in tests still passed. A deliberate 500 ms timeout printed the server log and left no velad process or vela-webui-* directory.

## Fresh clone checks

At ab2650a, go build ./..., go vet ./..., the uncached service race test, make test, make lint (zero issues), make check-neutrality, make build-auth, make test-webui twice, make test-e2e, make test-s3 and make validate-examples passed. Local Node was v26.15.1. Hosted CI was not run.
make docker-auth passed with Docker warnings for the VELA_AUTH_DB and VELA_AUTH_SOCKET path variables.

## Second review of P00.plan-R1 (499eed7)

- internal/index/index.go:143–181 records the origin of each file when loading it. A custom file replaces only its matching entry. internal/server/public.go:219–225 checks the resolved name and limits the restriction to embedded files.
- With the previous handler substituted through a Go overlay, TestCustomManagementAssets (internal/server/delivery_test.go:184) failed on all three custom names and ./upload.js in both configurations. The new and existing asset tests passed together on 499eed7.
- An independent temporary test replaced one script at a time. For normal and ./ paths, the custom file returned 200, the expected bytes and immutable caching for its versioned URL. The two remaining embedded scripts returned 404 with both switches off. This passed on master and 499eed7 and reproduced the regression on ab2650a.
- Fresh clone at 499eed7 passed go build ./..., go vet ./..., make test, lint, check-neutrality, build-auth, test-webui twice, test-e2e, test-s3, validate-examples and docker-auth. The same two Docker path warnings remain. No open findings.
