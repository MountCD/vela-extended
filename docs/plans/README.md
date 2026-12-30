# Implementation plans

Web management, drag and drop, and accounts for Vela, split into plans that run
one after another. Each plan is divided into stages, each stage into tasks. A
stage is the amount of work for **one session**.

| Plan | Result | Specifications |
| --- | --- | --- |
| [00 Baseline](00-baseline.md) | The branch builds, tests are green, browser tests can run | none |
| [01 File management](01-file-management.md) | Complete file management in the browser without scripts | [MGT](../specs/webui-management.md), [design](../specs/webui-design.md) |
| [02 Drag and drop](02-drag-and-drop.md) | Upload queue, dropping files and folders, moving by dragging | [DND](../specs/webui-drag-drop.md) |
| [03 Vela Auth server](03-vela-auth-server.md) | `vela-auth`: accounts, passwords, OIDC, account pages | [AUTH](../specs/vela-auth.md) part A |
| [04 Accounts and personal spaces](04-accounts-and-personal-spaces.md) | Sign-in to `velad` with an account, private "My files" | AUTH part B, [ACC](../specs/user-access.md) 1–6 |
| [05 Sharing and access](05-sharing-and-acl.md) | Shared spaces, grants, sharing by users | ACC 7–11 |
| [06 Passkeys](06-passkeys.md) | WebAuthn sign-in | [PK](../specs/passkeys.md) |
| [07 Integration and release](07-integration-and-release.md) | Whole-system tests, deployment, documentation | all |
| [Final integrity review](final-integrity-review.md) | Independent review of everything together | all |

Order: 00 → 01 → 02 → 03 → 04 → 05 → 06 → 07 → final review. The only permitted
overlap: 02 and 03 touch different code and may run in parallel after 01.

[progress.md](progress.md) is the only place that records state.

## Rules for the implementing session

You implement **one stage**. You have not seen the other sessions, and they will
not see yours. What you do not write down is lost.

### Before you start

1. Read [AGENTS.md](../../AGENTS.md), this file, the header of your plan, your
   stage, and the specification sections named in the stage. Read them in full;
   they contain decisions that look optional and are not.
2. Read [progress.md](progress.md). Start only if every earlier stage is
   `approved`, and read the notes left for you.
3. Check: right branch, `git status` clean, `go build ./...` and `go vet ./...`
   succeed. If not, stop and report. Do not repair what you did not break.

### While you work

4. Do the tasks in order. For each task: write the listed tests, see them fail
   for the expected reason, implement, see them pass, run the task's checks,
   commit with the given message.
5. **Do not make decisions that belong to the plan.** Names, signatures, routes,
   texts, limits, status codes, SQL and the order of checks are given. You choose
   only: names of unexported helpers, the inside of functions, the arrangement of
   test code.
6. **Stop rule.** If the specification and the code contradict each other, if
   something needed is missing, or if a test can only pass by weakening it: stop
   this task, describe the problem in progress.md under "Blocked" with file, line
   and the options you see, and end the session. A stopped stage is a good
   result. A guessed decision in access control or authentication is not.
7. Never weaken, skip or delete an existing test to get to green. Never add a
   dependency that the plan does not name. Never touch files outside the stage's
   list, except tests and documentation that must follow your change.
8. Specification sections and plan stages marked **(critical)** are implemented as
   written, including the order of steps.
9. If the stage does not fit into your session, finish the current task, commit,
   and record in progress.md which task comes next. Never leave a half-done task.

### Before you finish

10. Run the stage's checks. All must pass on a clean tree.
11. Update progress.md in a commit of its own (`docs(plans): …`): status `review`,
    first and last commit, and **notes**: anything surprising, anything the next
    stage must know, every place where you had a choice and what you chose.

### Commits

Atomic, Conventional Commits, one logical change, each with green tests and
lint. Code with its tests is one commit; documentation is a separate one; a
refactoring never shares a commit with a change in behavior. Do not squash.

## Checks

| Command | When | Time |
| --- | --- | --- |
| `go test -race -count=1 ./path/...` | each task, the packages you touched | seconds |
| `make test` | end of each stage | about 2 minutes |
| `make lint` | end of each task | about 1 minute |
| `make check-neutrality` | end of each stage | seconds |
| `make test-webui` | stages that touch templates, styles, scripts or handlers | minutes |
| `make test-e2e`, `make validate-examples` | delivery, headers or proxy examples changed | minutes, Docker |
| `make test-s3` | storage or upload path changed; end of each plan | minutes, Docker |
| `make test-oidc` | after task 03.5.3 introduces it, at the end of that stage and each later stage through plan 07 | minutes, Docker |

Do not run `make lint` and `make test` at the same time.
`TestPublicIndexDuringHiddenMove` needs about 30 seconds, has a 10 second deadline
inside, and fails with "context deadline exceeded" on a loaded machine. If only
this test fails, repeat it alone before you search for a bug.

When `style.css` changes, the hash in three fixtures changes with it. In the same
commit, replace the old `style.css?v=…` value in
`internal/server/testdata/index/{root,docs,sub}.html` with the new one from the
test's failure output. No other difference is acceptable.

## Reviews

Three levels. The reviewer is never the session that wrote the code.

| Level | After | Scope |
| --- | --- | --- |
| Stage review | every stage | the commits of the stage |
| Plan review | the last stage of a plan | all commits of the plan |
| [Final integrity review](final-integrity-review.md) | plan 07 | everything since `v0.11.1` |

Which model does which review: see [Models and effort](#models-and-effort).

### Stage review

Input: the plan's stage, the specification sections it names, `git diff` of the
commit range in progress.md. Do this:

1. Go through the tasks and check each requirement against the code. Write down
   the file and line that satisfies it. "Looks fine" is not evidence.
2. Go through the stage's **review questions**; answer each with evidence.
3. Check the tests: would each fail if the behavior were wrong? Break one
   important line on purpose, see the test fail, restore it.
4. Run the stage's checks yourself.
5. Look for what is there but should not be: extra features, changed public
   behavior, new dependencies, edited tests.

### Findings

One file per review: `reviews/<plan>-<stage>.md`, for example `reviews/01-3.md`,
plan reviews `reviews/01-plan.md`. Format as in AGENTS.md, IDs `P01.3-R1`:

```markdown
# Review 01.3 (commits abc1234..def5678)
Verdict: changes required | approved

## P01.3-R1 [severity: high|medium|low] Short title
- Where: path/to/file.go:123
- Problem: what is wrong, how to trigger it, which section it violates
- Suggestion: how to fix it
- Status: open
```

- `high`: security, data loss, wrong access, broken contract. `medium`: wrong
  behavior, missing test for a required case. `low`: clarity, naming.
- Verdict `approved` requires: no open `high` or `medium`, checks green.
- Report only what you verified. If you suspect something and cannot confirm it,
  say so in a section "Not verified".
- The reviewer does not fix code.

A new session fixes the findings, one commit each (`fix(P01.3-R1): …`), sets
`Status` to `fixed (<commit>)` or `rejected: <reason>`, and asks for a second look
at exactly these findings. After two rounds with open `high` findings, stop and
ask the owner.

## Models and effort

Available: GPT-6.2 Sol and GPT-6.3 Astra. No subagents: every stage and every
review is a session of its own, one after another. Cost matters, so nothing runs
at a higher effort than listed.

Sol at `medium` is the default. Astra is used where a mistake is dangerous. **Do not
raise Sol above `medium`;** if that is not enough, use Astra at `low`.

| Model and effort | Implements |
| --- | --- |
| Sol `low` | 00.1, 07.2 |
| Sol `medium` | 00.2, 01.2 to 01.7, all of 02, 03.1, 03.5, 03.6, 04.5, 04.6, 05.1, 05.2, 05.5, 05.6, 06.2, 06.4, 07.1, 07.3 |
| Astra `low` | 01.1, 03.2, 03.3, 04.1, 04.2, 04.3, 05.4, 06.1, 06.3 |
| Astra `medium` | 03.4, 04.4, 05.3 |

| Review | Model and effort |
| --- | --- |
| stages implemented by Sol | Sol `medium` |
| exceptions: 01.3, 03.5, 04.5, 05.1, 05.2, 05.5 | Astra `low` |
| stages implemented by Astra | Astra at the effort of the stage |
| plans 00 and 02 | Sol `medium` |
| plans 01 and 07 | Astra `low` |
| plans 03, 04, 05, 06 | Astra `medium` |
| final integrity review | Astra, effort per session in [its table](final-integrity-review.md#sessions) |

- Findings are fixed by the model and effort that implemented the stage. If a
  stage implemented by Sol fails its review twice, Astra `low` takes it over.
- Start a new session for every stage; do not continue an old one.
- To save more, lower the reviews by Sol to `low`. Do not lower the plan reviews of
  03 to 05.

## Branches

- One branch per plan from `master`: `plan/01-file-management`. Plan 00 starts from
  `feat/web-write`. In a Coordinator project use the prefix `claude/`.
- After the plan review is approved: pull request to `master`, merge commit, no
  squash, so that atomic commits survive.
- Everything new is off by default, so `master` stays releasable. Exception: do
  not tag a release between the merges of plan 00 and plan 01, because web writes
  are incomplete there.
- Opening and merging pull requests is the owner's decision. Prepare, then ask.

## Acceptance criteria

| Criterion | Proven in |
| --- | --- |
| Every file operation works without scripts | 01.7.1 |
| A new directory opens at once | 01.3 |
| Batches are atomic | 01.6, 05.4 |
| The trash restores groups as a whole | 01.6.3 |
| Dropping files and folders, and moving by dragging, work | 02.3, 02.4 |
| Progress, cancel and retry work | 02.2 |
| Accounts are created with `velad user`; the temporary password is shown once | 03.5 |
| The first sign-in requires a new password | 03.3 |
| A changed username keeps files, rights and links | 03.6, 04.6 |
| Personal files are always private, for every transport and key | 04.3 |
| An account sees only its spaces, its grants and public files | 04.5, 05.2 |
| An owner can share a directory; a revocation works with the next request | 05.5, 05.1 |
| `ro` and `rw` hold in every operation | 05.6 matrix, 05 plan review |
| Disabling an account ends its sessions | 03.2, 04.4 |
| With `oidc`, API keys cannot sign in to the web interface | 04.4 |
| CLI and REST API stay compatible | 07.1.3 |
| Passkeys work with a virtual authenticator | 06.4 |

## Decisions that apply everywhere

| Topic | Decision |
| --- | --- |
| Language | code, comments, messages, documentation: American English |
| Scripts off | every task works, except passkeys |
| Defaults | `VELA_WEB_WRITE=off`, `VELA_WEB_AUTH_MODE=key`; an existing installation behaves as before after an upgrade |
| REST API v1, CLI | unchanged, apart from new `velad user` commands |
| No deletion of accounts, no quotas, no e-mail, no admin web interface | out of scope for all plans |
| Files of accounts | stay when an account is disabled |
| Dependencies | only those named in the plans, each justified in AGENTS.md |
