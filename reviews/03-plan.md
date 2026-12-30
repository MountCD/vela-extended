# Plan 03 review through 6c14122

Verdict: approved.

## Threats and residual risks

Paths below are relative to `internal/auth`. Tests named without a path are
in `authcmd` or `account`.

| Scenario | Control and limit | Evidence |
| --- | --- | --- |
| Guessing from one address | IP reservations precede password verification, including re-entry. | `account/account.go:77`, `account/credentials.go:59–78`, TestAccountPasswordReentryThrottle |
| Guessing passwords for one account from many addresses | The username bucket follows the account across IPs. The limit also applies to unknown names. | `account/limiter.go:33–75`, TestLimiter, TestSignInSharesLimiterAcrossUserExistence |
| Stolen session cookie | A copied bearer cookie works until expiry or revocation. HttpOnly and Secure in production reduce exposure. Credential changes require password re-entry. | `web/forms.go:36–44`, `account/credentials.go:18–56`, TestSessionExpiryAndActivity, TestAuthWebSetupAndCookies |
| Stolen access token | Replay remains possible during its lifetime. Session deletion cascades to tokens. | `store/migrations/0001_init.sql:45–52`, TestProviderSessionRevocation |
| Stolen backup | Password hashes and cookie hashes do not protect the signing keys. Treat a disclosed backup as a key compromise. The backup test covers preservation and file handling. | `store/migrations/0001_init.sql:4,15,54–60`, `docs/vela-auth.md:54–60` at repository root, TestBackupRequiresSourceAndPreservesAccount |
| Links to browser GET routes | Root redirects. Account and credential pages display forms. Logout asks for confirmation. Login and setup resolve the browser binding. An existing session can complete an authorization for the registered callback. Health, assets, discovery and JWKS return data. | `web/account.go:12–72,165–175`, `web/forms.go:97–117`, `provider/provider.go:90–120`, TestBrowserBindingAndForceLogin, TestAccountPagesSessionOwnership, TestProviderRouteIsolation |
| Cross-origin POST | Login, setup, credentials, revocation and logout check origin and a binding-derived token. Directory, token and revocation protocol calls use client authentication. Administration uses the Unix socket. | `web/forms.go:50–76,98`, `web/account.go:39–61`, `web/directory.go:38`, `provider/provider.go:121–130`, TestAuthWebHeadersAndPostOrder, TestDirectoryLookup, TestProviderRejectsInvalidTokenCredentials |
| Clickjacking | Page CSP denies framing. | `web/middleware.go:92`, TestAuthWebHeadersAndPostOrder |
| Hostile client | Only the configured ID and redirect URI, code flow and S256 challenge are accepted. | `provider/provider.go:90–108`, `provider/storage.go:78–93`, TestProviderRouteIsolation, TestProviderRejectsInvalidTokenCredentials |
| Request ID in a second browser | Lookup and completion require the initiating browser binding. | `web/forms.go:107`, `provider/storage.go:107–123`, TestBrowserBindingAndForceLogin |
| Slow client | Server header, read and write deadlines are 5, 15 and 20 seconds. | `authcmd/run.go:200–201`. TestServeHealthcheckAndSocketCleanup covers startup. No timed slow-client test was run. |
| 10,000 simultaneous sign-ins | Four hash slots bound active Argon2id work. Pending requests still consume resources. The limiter caps entries per map. | `account/password.go:28–42`, `account/limiter.go:11,40–64`, TestHasherBoundsConcurrentWork, TestHasherCanceledQueue, TestLimiterCapacity. No 10,000-client load measurement. |

## Protocol scope

- [RFC 9700 sections 2 and 4](https://www.rfc-editor.org/rfc/rfc9700.html#section-2)
  and [OIDC Core 3.1](https://openid.net/specs/openid-connect-core-1_0.html#CodeFlowAuth).
  The provider checks the registered redirect URI exactly, rejects duplicate
  parameters, accepts only the confidential client's code flow and issues no
  refresh token. The independent verifier checks the ID token against JWKS
  (`authcmd/provider_flow_test.go:143–185`). The profile requires state and
  nonce, supports query responses and returns login_required for prompt=none.
  Bearer tokens are not sender-constrained. Plain HTTP is a local development
  exception. Plan 04 owns relying-party validation in velad.
- [RFC 7636](https://www.rfc-editor.org/rfc/rfc7636.html#section-4).
  `provider/storage.go:82–87` requires S256 and a canonical challenge.
  `authcmd/provider_flow_test.go:377–420` exercises wrong verifiers and reuse.
- [RFC 9207](https://www.rfc-editor.org/rfc/rfc9207.html#section-2).
  Discovery advertises issuer identification at `provider/discovery.go:27`.
  The success callback checks issuer, state and code at
  `authcmd/provider_flow_test.go:143`. An overlay added an issuer assertion to the existing invalid challenge
  redirect checks at line 355. TestProviderRouteIsolation passed. Direct 400
  responses do not exercise that assertion.

## Library changes

The Go module list ended at v3.57.1. Upstream
[v3.57.0](https://github.com/zitadel/oidc/releases/tag/v3.57.0) added resource
indicators. [v3.57.1](https://github.com/zitadel/oidc/releases/tag/v3.57.1)
fixed nonce validation for ID tokens issued at the authorization endpoint.
That security-relevant change concerns a response type Vela rejects
(`provider/client.go:37`, `provider/provider.go:103`). Vela separately
requires a nonce for code requests at `provider/storage.go:84`.
The dependency remains pinned to v3.56.0.

## Crash recovery and logs

Using the local binaries and a fresh temporary database, each iteration
recorded a live session ID and waited for `velad user revoke-sessions` to
succeed. A new login and another revocation ran concurrently with SIGKILL
after a random 30–250 ms delay. After each of 20 restarts, integrity_check
returned ok, foreign_key_check returned no rows and none of the accumulated
20 confirmed revoked IDs reappeared. Interrupted commands were not counted as
confirmed revocations.

The local OIDC scenario passed using the tagged test against a loopback
process. Its server log contained neither the generated client secret nor
the temporary password. The crash-run log also excluded the permanent password.

## Shared checks

The host build, vet, lint, neutrality check and all 27 Playwright tests
passed. The browser run used the two Makefile-built server binaries and
Playwright Chromium headless shell with two workers. The isolated race test
for TestPublicIndexDuringHiddenMove passed after a timeout during the first
full run. The subsequent full `make test` passed. A search for eight known
fixture values found no matches in the captured Go and Playwright test
output. No production code was changed.

## Docker verification at 3a24d3d

`make test-s3` passed all four packages against MinIO. `make test-oidc`
built both images but failed the health check on fresh volumes. See
[P03.5-R1](03-5.md) for the startup error and verified correction.

A disposable image built from the same source with explicit directory modes
passed `scripts/test-oidc.sh` with the production velad image. A second run
received SIGINT after account creation and exited 130. Both runs removed all
containers, networks, volumes and temporary directories belonging to the test.
Both services ran as 65532:65532. Snapshots of docker inspect, docker top and
container logs plus script output contained none of the client secret,
temporary password or permanent test password.

## Independent follow-up at 6c14122

The two final directory copies now set mode 0700. The startup checks are
unchanged. The committed production images passed `make test-oidc` on fresh
volumes. A read-only mount of the running server's volumes confirmed 0700
on /data and /socket, 0600 on /socket/admin.sock and 65532:65532 ownership
on all three paths.

The normal run exited 0 and the interrupted run exited 130. Both removed
their containers, network, volumes and temporary directory. The same three
credentials were absent from the sampled output. This check does not cover
every ephemeral token. BuildKit flagged VELA_AUTH_DB and VELA_AUTH_SOCKET
by name. Both values are filesystem paths.

`make test`, `make lint` and `make check-neutrality` passed. No open findings
remain. Existing volumes keep their previous permissions.
