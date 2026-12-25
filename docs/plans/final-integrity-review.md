# Final integrity review

The last gate before release. Everything since `v0.11.1` is examined together, by
somebody who wrote none of it.

**Who:** GPT-6.3 Astra in six sessions, one after another, without subagents.
**Scope:** `git diff v0.11.1...master`, all specifications in `docs/specs/`, all
plans, all earlier reviews.
**Budget:** no limit on length. If a session does not finish its part, continue in
another one with the same effort. Finishing early is not a goal.
**Output:** `docs/plans/reviews/final.md` (summary, verdict, findings) and one file
per track `reviews/final-<letter>.md` with the evidence.

Plan and stage reviews looked at parts. Their approval proves nothing here: errors
in a large change hide **between** parts, in assumptions that one part makes about
another. Read old findings as hints about where the work was hard, not as proof
that it is now right.

## Sessions

| # | Part | Effort |
| --- | --- | --- |
| 1 | phase 0, tracks A and C | `high` |
| 2 | track B | `high` |
| 3 | track D | `medium` |
| 4 | tracks E and F | `medium` |
| 5 | tracks G and H | `medium` |
| 6 | phases 2, 3 and 4 | `high` |

A session knows of the others only what is in the files under **Output**. Commit
them at the end of each session (`docs(review): …`) and set its row in
[progress.md](progress.md) to `done`. Sessions 2 to 5 do not depend on each other;
session 6 needs all of them.

## Rules

1. **Evidence.** A statement counts only with a file and line, a command with its
   output, or a test that fails without the property. "I looked and found nothing"
   lists what was looked at.
2. **Verify before reporting.** Every finding is reproduced: a failing test, a
   request with its answer, or a complete chain of code lines. What cannot be
   confirmed goes to "Not verified" with the reason.
3. **Specifications can be wrong.** If code and specification agree and the result is
   unsafe or surprising, that is a finding, too.
4. The review does not fix code. Experiments happen in a copy.
5. Severity as in [README](README.md). Release needs zero open `high` and `medium`.

## Phase 0: Preparation (session 1)

- [ ] Fresh clone. Run all checks of the README table; record times and results. If
  one fails, stop: the review starts with a green tree.
- [ ] Read all specifications completely, then AGENTS.md. Write down in `final.md`,
  in your own words, the **ten most important promises** of the system and for each
  the parts of the code that must cooperate to keep it.
- [ ] List all entry points: HTTP routes of both servers, socket operations,
  commands, environment variables, files read at startup, cookies. Generate the
  list from the code, not from the documentation, and compare the two.
- [ ] Measure the change: files and lines per package. Give each track its files and
  make sure that every changed file belongs to at least one track.

## Phase 1: Tracks (sessions 1 to 5)

Before a track, read: this file, the specifications the track needs, its file
list, and the ten promises. Its result is its file with evidence for every point,
findings, and a list of **assumptions it relies on that another track must
confirm**.

### A. Access and privacy

`internal/access`, `internal/service`, ACC.

- [ ] For every exported method of `Service`: which principals, which check, before
  and inside the transaction, on which path. As a table with lines.
- [ ] For every SQL statement that writes `objects`, `trash`, `grants`, `spaces`: how a
  request reaches it and which check it passed.
- [ ] Every place where data about an object leaves the service: DTO, listing,
  count, time, conflict detail, error text, symlink target. Who can see it?
- [ ] Write an independent implementation of `Level` from the text of ACC only, and
  compare it with the real one on 100000 random cases.
- [ ] Attack as: anonymous, key with a prefix, recipient `ro`, recipient `rw`, root
  grant, former recipient, disabled account.

### B. Accounts and protocol

`internal/auth`, `cmd/vela-auth`, `internal/oidcclient`, `internal/server/oidc.go`,
AUTH, PK.

- [ ] Draw all states of an account, a session, an authorization request, a code, a
  token and a ceremony with all transitions found **in the code**; compare with
  the specifications.
- [ ] Session swapping, fixation, replay, mix-up, downgrade of PKCE, open redirects,
  request forgery on every route, clickjacking.
- [ ] Every configuration option passed to a library, and every option **not** passed
  whose default matters.
- [ ] Time: clock differences between the servers, expiry at the exact boundary,
  daylight saving does not matter, a clock that jumps.
- [ ] Cryptography: randomness, comparison, parameters, storage, rotation.

### C. Data

`internal/store`, `internal/auth/store`, migrations, transactions, blobs, janitor,
backup.

- [ ] Every transaction: what it reads before it, what may change in between.
- [ ] Crash after every step of upload, move, trash, restore, purge, account creation.
- [ ] Invariants as SQL queries (no non-private personal object, no grant without an
  account, no overlapping spaces, no blob without a reference older than the
  grace period, ...). Run them after all test suites and after the model test.
- [ ] Queries without an index on large tables; measure with 200000 objects, 1000
  accounts, 10000 grants: index page, sign-in check, move of 10000 objects, trash.

### D. HTTP surface

`internal/server`, `internal/auth/web`, delivery, proxies, logs.

- [ ] Every route × method × kind of viewer: status, cache headers, `Vary`, CSP,
  cookies. Generate the table by a program against a running server.
- [ ] Request smuggling through form fields: repeated fields, wrong types, huge
  counts, invalid UTF-8, NUL, percent encoding, mixed normalization of paths.
- [ ] Resource use: slow bodies, many parts, large selections, many sign-ins, many
  open flows. What limits each?
- [ ] Every log line of a full test run, searched for secrets, queries, submitted
  usernames, and paths of management requests.
- [ ] nginx and Caddy examples against a real server.

### E. Browser

Templates, styles, scripts, [webui-design](../specs/webui-design.md), MGT, DND.

- [ ] Every page without scripts, by keyboard only, at 320 px, at 200% zoom, in both
  color schemes, with 255-byte names. Take screenshots and look at them.
- [ ] Every text against the specifications and the design's language rules.
- [ ] Scripts: state machine of the queue, leaks, untrusted text, behavior when the
  server answers something unexpected.
- [ ] Follow a new user through the whole product, from the temporary password to
  sharing a directory. Note every moment of doubt.

### F. Contracts and compatibility

`api`, `client`, `internal/cli`, `internal/velad`, themes.

- [ ] API v1 and `--json` output unchanged: compare types, codes, and real answers
  with `v0.11.1`.
- [ ] Old CLI with new server, new CLI with old server, old theme with new server.
- [ ] Defaults: start the new version with an old environment file. What is
  different?
- [ ] Architecture rules hold, and the binaries link only what they should.

### G. Tests

All tests of the change.

- [ ] Mutation by hand: 40 deliberate faults in critical places (invert a condition,
  drop a check, swap an order, widen a prefix, remove a transaction). Run the
  suites. Every survivor is a finding with the missing test.
- [ ] Tests that cannot fail, that repeat the implementation, that depend on time or
  order, or that were weakened during the plans (`git log -p` on test files).
- [ ] Rows of specification tables without a test.

### H. Operation

Images, scripts, examples, documentation, upgrade.

- [ ] Install by the documentation alone. Upgrade from `v0.11.1`. Restore from a
  backup. Rotate the client secret. Recover a user who lost password and passkeys.
- [ ] Containers: user, permissions, volumes, health checks, signals, secrets in
  metadata.
- [ ] What the operator sees when something is misconfigured: ten realistic
  mistakes, ten messages.
- [ ] Licenses and known vulnerabilities of new dependencies (`govulncheck`).

## Phase 2: Seams (session 6)

- [ ] Take the assumptions from all tracks. For each, find the code that guarantees
  it. Unconfirmed assumptions are findings.
- [ ] Follow these eight stories through **all** layers, reading the code line by
  line, not the summaries:
  1. a temporary password becomes a session with a personal space;
  2. an upload during which the account is disabled;
  3. a shared directory is renamed, moved to a shared space, trashed, restored;
  4. a recipient tries everything to keep a file after revocation;
  5. a file is published, moved into a personal space, linked before and after;
  6. the provider fails in the middle of each step of a sign-in;
  7. an installation switches from `key` to `oidc` and back;
  8. a request from a hostile page to every state-changing route.
- [ ] Return to the ten promises of phase 0. For each: kept, with evidence, or not.

## Phase 3: Challenge (session 6)

- [ ] For each `high` and `medium` finding of sessions 1 to 5: read only its place and
  its claim, not the reasoning, and try to **refute** it. Keep what survives.
- [ ] Findings of this session have nobody left to challenge them: mark them, and the
  session that fixes one reproduces it first.
- [ ] Go through the list of examined areas and ask: what was not looked at, where
  would a defect still hide? Examine the three best answers.

## Phase 4: Result (session 6)

`final.md` contains: verdict (release or not), findings by severity, the ten
promises with evidence, coverage by file, assumptions, what was not verified and
why, and residual risks the owner should know in plain words.

Fixes are made in new sessions (README rules). Then a second pass checks each fix
**and its surroundings**, and repeats phase 2 for the stories it touches. If
fixes changed access, sessions or transactions, tracks A, B or C run again in
full.
