# Plan 03: Vela Auth server

**Goal:** a separate server `vela-auth` that manages accounts and signs people in
through OpenID Connect. `velad` does not use it yet, except for `velad user`.

**Branch:** `plan/03-vela-auth-server`, from `master` after plan 01.

**Specifications:** [AUTH](../specs/vela-auth.md) part A (sections 1 to 13),
[webui-design](../specs/webui-design.md).

**Architecture:** one small package per responsibility, with the account rules in
the middle and the OIDC library at the edge. Sessions are the root of all
rights: deleting one removes its tokens and unfinished sign-ins through foreign
keys.

## Global constraints

- This plan is security critical in every stage. **Stop** rather than improvise
  (README rule 6).
- Pure Go, no cgo. New dependencies: `github.com/zitadel/oidc/v3` v3.56.0 and what it
  needs; `golang.org/x/crypto` at its newest version. Update the list in AGENTS.md
  with the reason in the commit that adds one.
- `cmd/vela` and `cmd/velad` never link the OIDC provider library.
- Never in a log: AUTH 13.
- `rand.Read` from `crypto/rand` for every secret. Comparisons of secrets with
  `crypto/subtle`.
- Times come from an injected `func() time.Time`, except inside the library.
- Pages work without scripts and load none.

The code in `internal/auth` and `cmd/vela-auth` was a first draft. Its ideas are
right (generation check, one-time password, private socket). Its schema was
never released and is replaced.

---

## Stage 3.1: Structure, configuration, database

Read AUTH 1, 2.

### Task 3.1.1: Packages

- [ ] Move the existing code into the packages of AUTH 1.1 without changing
  behavior: `users.go`, `sessions.go`, `activation.go` → `account` and `store`;
  `admin.go` → `adminsock` (server) and `adminclient` (client, DTOs). Tests move
  along and stay green.
- [ ] `internal/archtest`: the rules of AUTH 1.1. Add a test in the style of
  `TestCLIDoesNotLinkS3` for `cmd/vela` and `cmd/velad`.
- [ ] Commit: `refactor(auth): split the account server into packages`

### Task 3.1.2: Configuration and commands

**Produces:** `config.Load(fs *pflag.FlagSet, lookup func(string) (string, bool))
(*Config, error)`; `authcmd.Main(ctx, args) int`.

- [ ] AUTH 1.2 with all validation rules. Share `parseProxies` logic by copying, not
  by importing `internal/config`.
- [ ] `serve` listens on the HTTP address and the socket, runs cleanup at start and
  hourly, shuts down within 30 seconds, and removes its socket file.
- [ ] `backup`, `healthcheck` (GET `/healthz` on the listen port through loopback),
  `version`.

**Tests:** a table for every rule: issuer with path, slash, `http` in secure
mode, public host in insecure mode, `auth.localhost`, equal hosts, short secret,
missing secret file; all errors are reported together; backup creates 0600 and
refuses an existing file.

- [ ] Commit: `feat(auth): configuration and commands`

### Task 3.1.3: Database

**Files:** `internal/auth/store/{store.go,migrations/0001_init.sql,…}`

- [ ] Schema and pragmas exactly as in AUTH 2. Repository methods per table; no
  business rule in SQL except the guarded updates named in AUTH.
- [ ] `Cleanup(ctx, now, idle)` as specified.

**Tests:** pragmas are active (query them); file modes; deleting a session
removes its tokens and auth requests; a newer schema version is refused; two
processes can open the file; cleanup removes exactly the expired rows.

- [ ] Commit: `feat(auth): database schema for accounts, sessions and tokens`

**Review questions**

1. `synchronous=FULL` and `foreign_keys=1`: proven for every connection, also after a
   reconnect?
2. Does any package import something AUTH 1.1 forbids, tests included?

---

## Stage 3.2: Accounts and sessions (critical)

Read AUTH 3 to 6.

### Task 3.2.1: Passwords

**Files:** `internal/auth/account/password.go`

**Produces:** `type Hasher struct{…}` with `Hash(ctx, password) (string, error)`,
`Verify(ctx, password, encoded string) (ok, outdated bool, err error)`;
`CheckNew(password, username string) error`.

- [ ] AUTH 4: normalization, limits, PHC string, semaphore, dummy hash.

**Tests:** a known vector for the PHC string; `é` composed and decomposed verify
each other; 14 and 15 characters, counted in code points; 4 and 5 different
characters; 1024 and 1025 bytes; invalid UTF-8; password equals the username in
another case; malformed PHC strings do not panic; outdated parameters are
reported; ten parallel hashes never exceed four at once; a canceled context
leaves the queue.

- [ ] Commit: `feat(auth): password hashing and rules`

### Task 3.2.2: Throttling

**Produces:** `Limiter.Allow(ip netip.Addr, username string) (retryAfter
time.Duration, ok bool)`, `Limiter.Fail(ip, username)`; an empty username uses the
IP bucket only.

**Tests:** both buckets, refill, IPv6 `/64`, mapped IPv4, 10001 entries, unknown and
known names behave the same.

- [ ] Commit: `feat(auth): limit failed attempts by address and account`

### Task 3.2.3: Sign-in, setup, sessions

**Produces (package `account`, type `Service`):**

```go
SignIn(ctx, SignInInput{Username, Password, UserAgent, IP}) (Session, string, error) // session, token
FinishSetup(ctx, token string, in SetupInput) (Session, string, error)
Resolve(ctx, token string) (User, Session, error)      // full sessions only
ResolveSetup(ctx, token string) (User, Session, error) // setup sessions only
SignOut(ctx, token string) error
Sessions(ctx, userID string) ([]Session, error)
RevokeSession(ctx, userID, sessionID string) error
RevokeOthers(ctx, userID, keepSessionID string) error
ChangePassword(ctx, token string, in ChangePasswordInput) (newToken string, err error)
ChangeUsername(ctx, token, newName, password string, ip netip.Addr) error
Create, Info, List, SetDisabled, ResetPassword, RevokeAll // administration
```

Errors: `ErrInvalidCredentials`, `ErrThrottled{RetryAfter}`, `ErrUsernameTaken`,
`ErrInvalidUsername`, `ErrWeakPassword{Reason}`, `ErrNotSignedIn`, `ErrUnknownUser`.

- [ ] The table of AUTH 3 and the generation guard. Hashing happens outside the
  transaction, the guard inside.
- [ ] `ChangePassword` gives the current session a new token and keeps its ID.

**Tests:** every row of the operations table, checking sessions, tokens,
generation, and status; the matrix status × operation; a race: reset the password
between verification and transaction (hook in the hasher) → sign-in fails; setup
with an expired temporary password; setup twice; setup session refused by
`Resolve`; idle and absolute expiry with a fake clock; `last_seen_at` at most
hourly; disabling ends sessions, enabling does not revive them; username change
in case only; a taken username inside setup leaves the temporary password valid.

- [ ] Commits: `feat(auth): sign-in and sessions`, `feat(auth): account setup`,
  `feat(auth): change password and username`

**Review questions**

1. List every way a session can begin. For each: which proof, which guard against
   concurrent revocation?
2. Measure the time of a failed sign-in for a known, an unknown, a disabled and a
   pending account. Do they differ?
3. Is there a path that checks a password without consulting the limiter?
4. After each administrative operation: can anything issued before still be used?

---

## Stage 3.3: Pages for sign-in and setup

Read AUTH 6, 7.1, 7.3, 7.4, 10, 13.

### Task 3.3.1: Server shell

**Files:** `internal/auth/web/{server.go,middleware.go,assets.go,templates/*.html}`

- [ ] Routing table, request ID, client IP (trusted proxies as in `velad`), access
  log without query, recover, headers of AUTH 10, body limit, themed error page.
- [ ] Assets: `style.css`, `favicon.svg` from `index.Load("")`, own layout and pages.
  New classes only if the design document lacks one; then record it.
- [ ] Cookies as in AUTH 6. CSRF and origin check in one function that every `POST`
  passes, in the order origin, body, token.

**Tests:** headers of every route, exact CSP with the client origin; cookies in
secure and insecure mode, attribute by attribute; `POST` without origin
headers, cross-site, with a wrong token; log lines contain no query.

- [ ] Commit: `feat(auth): web server for account pages`

### Task 3.3.2: Browser binding and auth requests

- [ ] Package `account` or `provider`, as fits AUTH 1.1: `AuthRequests` with
  `Create`, `ByID(ctx, id, binding)`, `Complete(ctx, id, sessionID)`. `ByID` takes the
  binding as a parameter, so that nobody can forget it.
- [ ] AUTH 7.1 for `/login` and `/setup`.

**Tests:** foreign binding, missing cookie, expired, completed, unknown → the
same page, byte for byte apart from the request ID; two tabs share one binding.

- [ ] Commit: `feat(auth): bind sign-in requests to the browser`

### Task 3.3.3: Sign-in and setup pages

- [ ] AUTH 7.3 and 7.4.

**Tests:** the table of 7.3 with and without `request`; `force_login`; every error
text; input kept except passwords; throttling with `Retry-After`; setup without,
with a wrong, and with an expired session; the complete path create → sign in →
setup → `/account`; browser test tagged `@noscript`.

- [ ] Extend `test/webui/helpers.js` with a fixture `auth` that starts `vela-auth` in
  insecure mode on a free port as `http://auth.localhost:PORT`.
- [ ] Commit: `feat(auth): sign-in and first-time setup`

**Review questions**

1. Perform the attack of AUTH 7.1 with two browser contexts. At which step does it
   fail?
2. Where could a password, token or username reach a log, an error page, or the
   browser's history?
3. Does the form post work in Chromium with a client origin that differs from the
   issuer?

---

## Stage 3.4: OpenID Connect (critical)

Read AUTH 7, 8, 9. Read the library's `pkg/op/storage.go` and its
`example/server/storage` for the shape of the interface, not for policy.

### Task 3.4.1: Keys

- [ ] AUTH 9: signing keys with rotation, crypto key.

**Tests:** first start creates both; restart keeps them; rotation after 90 days
keeps the old key in the key set for 24 hours; a token signed before the rotation
verifies after it.

- [ ] Commit: `feat(auth): signing keys with rotation`

### Task 3.4.2: Storage adapter

**Files:** `internal/auth/provider/storage.go`

- [ ] The table of AUTH 8.3, one method after the other. Methods marked unreachable
  return an error that contains "not supported".

**Tests:** per method. For `AuthRequestByCode`: 20 goroutines with the same code,
exactly one succeeds, and the tokens of that request are gone afterwards.

- [ ] Commit: `feat(auth): storage for the OpenID provider`

### Task 3.4.3: Routes

**Files:** `internal/auth/provider/{provider.go,discovery.go}`

- [ ] AUTH 8.1 and 8.2: options, guards, own discovery document.

**Tests:** the discovery document equals a fixture; every library route that is
not in the table answers 404 (`/oauth/introspect`, `/device_authorization`,
`/end_session`, `/keys`, `/healthz` is ours); no `Access-Control-*` header on any
route with an `Origin`; wrong methods.

- [ ] Commit: `feat(auth): OpenID Connect endpoints`

### Task 3.4.4: Protocol tests

**Files:** `internal/auth/provider/flow_test.go`

- [ ] A small client in the test (cookie jar, PKCE) runs the whole flow against the
  real server. Then all negatives of AUTH 19, third point, that concern the
  server, one test each.
- [ ] Verify the ID token with `github.com/coreos/go-oidc/v3` v3.22.0: an independent
  implementation, and the one `velad` will use. It becomes a direct dependency
  here.
- [ ] Revocation: after `/revoke`, after sign-out, disable, reset, `RevokeAll`,
  `userinfo` fails at once, and a waiting code becomes worthless.

- [ ] Commit: `test(auth): protocol flow and negatives`

**Review questions**

1. For every parameter of `/authorize` and `/token`: who checks it, the library or
   we? Give both places. What if it is missing, repeated or empty?
2. Open the library's `op.go`: is there any handler we expose without intending to?
3. Is a code worthless after 60 seconds, after use, after the session's end, and
   for another browser?
4. Search the test logs for codes, tokens and secrets.

---

## Stage 3.5: Administration and image

Read AUTH 11, 12, and the section "Local integration" below.

### Task 3.5.1: Socket and directory lookup

- [ ] Socket handler and client with the DTOs, error codes, and `issuer` of AUTH
  12.1; stale socket handling.
- [ ] Lookup endpoint of AUTH 11, throttled by the IP bucket on wrong secrets.

**Tests:** modes of directory and socket; second server on a live socket; stale
file; each error code; lookup for active, pending, disabled, unknown, different
case; wrong secret; `GET`.

- [ ] Commits: `feat(auth): administration socket`, `feat(auth): account lookup`

### Task 3.5.2: `velad user`

**Files:** `internal/velad/users.go`, tests

- [ ] Output and errors of AUTH 12.2. Times in UTC. `create` does only the account
  part here; plan 04 adds the space.

**Tests:** compare complete outputs with fixtures; every error text and exit code;
the temporary password appears only on stdout.

- [ ] Commit: `feat(velad): account commands with readable output`

### Task 3.5.3: Image and local stand

**Files:** `Dockerfile.auth`, `Makefile`, `scripts/dev-auth.sh`,
`scripts/test-oidc.sh`, `test/oidc/`, `.gitignore`

Local integration, decisions:

- Host names `vela.localhost:8080` and `auth.localhost:9090`. Not two ports of one
  name: cookies ignore ports. Browsers resolve `*.localhost` to loopback
  themselves. Inside Docker, a user-defined network with
  `--network-alias auth.localhost` resolves the same name to the container
  (verified with a static Go binary).
- Docker CLI only, no compose. Ports bound to 127.0.0.1. Both containers run as
  65532 and share a volume for the socket, mode 0700.
- `make dev-auth`: persistent profile in `.dev-data/auth-stand/` (ignored), secrets
  generated once with mode 0600, containers `vela-dev` and `vela-dev-auth`; prints
  URLs and how to create a user; a second call replaces the containers and keeps
  the data; `make dev-auth-stop` removes the containers.
- `make test-oidc`: temporary directories and secrets, random names and free
  ports, tests in `test/oidc` with build tag `oidc`, a `trap` removes containers,
  network and directories in every case. In this plan it covers only
  `vela-auth`: health, create through `docker exec`, sign-in, setup, code flow.
- The image gets a `HEALTHCHECK` with `vela-auth healthcheck`.
- Scripts are POSIX-compatible as far as the existing ones and pass shellcheck.

- [ ] Commits: `build(auth): image with health check`, `build: local stand for
  accounts`, `test(oidc): container tests`; CI job `oidc` runs `make test-oidc`.

**Review questions**

1. Who can open the socket: on the host, in each container, in another container
   on the same network?
2. What remains after `make test-oidc` is interrupted with Ctrl+C?
3. Does any secret appear in `docker inspect`, `ps`, or the script's output?

---

## Stage 3.6: Account pages

Read AUTH 3, 5, 10.

### Task 3.6.1: Username and password

- [ ] Forms and rules of AUTH 10. A wrong current password consumes both buckets.

**Tests:** each text; changing the password ends other sessions and their tokens
and keeps this one with a new cookie; a changed username is in the next
`userinfo` answer, `sub` unchanged; throttling.

- [ ] Commit: `feat(auth): change username and password`

### Task 3.6.2: Sessions and signing out

**Tests:** list, "This session", revoke one, revoke others, revoke an ID of
another account (404, no effect), sign-out page by GET changes nothing, by POST
ends the session; escaping of a hostile user agent.

- [ ] Commit: `feat(auth): session list and sign-out`

### Task 3.6.3: Documentation

- [ ] New `docs/vela-auth.md`: purpose, configuration table, endpoints, operations
  (backup, keys, lost passwords), limits. Links from `docs/README.md` and
  `docs/architecture.md`; AGENTS.md: map, dependencies, commands, new security
  invariants (browser binding, sessions as the only root of rights, no
  usernames in logs). CHANGELOG.
- [ ] Commit: `docs(auth): document the account server`

**Review questions**

1. Can an account page change or show anything of another account?
2. Does every change in AUTH 3's table have a page or command, and nothing more?

---

## Plan review

Beyond the README rules:

1. **Threats.** Write down for each: how it is prevented, file and line, test.
   Password guessing from one and from many addresses; stolen session cookie;
   stolen access token; stolen database backup; malicious link to every GET
   route; cross-site form to every POST route; clickjacking; a hostile client;
   a second browser with a known request ID; a slow client; 10000 parallel
   sign-ins.
2. **Conformance.** Compare the flow with RFC 9700 sections 2 and 4, OpenID
   Connect Core 3.1, RFC 7636, RFC 9207. Record deviations.
3. **Library update.** Read the changes of `zitadel/oidc` since v3.56.0. Is there a
   security fix?
4. **Failure.** Kill the process at random during a load of sign-ins and
   revocations, twenty times. After restart: no revoked session is alive, the
   database passes `PRAGMA integrity_check` and `foreign_key_check`.
5. Run the logs of all test suites through a search for all secrets used in them.
