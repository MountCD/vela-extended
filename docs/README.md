# Technical documentation

This directory describes the implementation and contracts maintained with the
code. User guides, CLI tutorials, and deployment walkthroughs belong on
[docs.xchunk.org/vela](https://docs.xchunk.org/vela); that website is maintained
separately. The root [README](../README.md) provides a short introduction and
Getting Started. [Deployment examples](../examples/README.md) document the
settings and assumptions needed to adapt the supplied configurations.

| Reference | Scope | Implementation |
| --- | --- | --- |
| [Architecture and HTTP contracts](architecture.md) | Layers, authorization, API surface, compatibility | `api/`, `client/`, `internal/server/`, `internal/service/` |
| [Directory policies](directories.md) | Inheritance, public filtering, API, cache, and move guarantees | `api/dirs.go`, `internal/service/dirs.go`, `internal/store/dirs.go` |
| [Configuration](configuration.md) | Defaults, precedence, validation, CLI profiles | `internal/config/`, `internal/cli/config/` |
| [Storage and recovery](storage.md) | Publication, collection, delivery, capacity, backup and migration guarantees | `internal/content/`, `internal/blob/`, `internal/r2/`, `internal/store/`, `internal/velad/` |
| [Theme contract](theme.md) | Template files, data, helpers, and browser constraints | `internal/index/`, `internal/server/public.go` |
| [WebUI design](specs/webui-design.md) | Visual style, components, and rules for extending the WebUI | `internal/index/theme/`, `internal/index/icons.go` |
| [Web sign-in](web-auth.md) | Sessions, signed-in views, caching, and browser policies | `internal/service/web.go`, `internal/service/webview.go`, `internal/server/web.go` |
| [Vela Auth server](vela-auth.md) | Account pages, OIDC, configuration and operation | `cmd/vela-auth/`, `internal/auth/` |
| [Contributing](../CONTRIBUTING.md) | Toolchain, verification, and change process | `Makefile`, `.github/workflows/` |

## Specifications and historical records

[Web management](specs/webui-management.md) describes opt-in browser writes.
Focused specifications of work in progress include
[drag and drop](specs/webui-drag-drop.md), [Vela Auth](specs/vela-auth.md),
[accounts and sharing](specs/user-access.md), and [passkeys](specs/passkeys.md). Each
states in its first lines what is implemented. The [implementation plans](plans/README.md)
divide this work into stages and record progress.

[SPEC.md](SPEC.md) defines the original design and API v1; section 21 records
accepted changes. [SPEC-storage.md](SPEC-storage.md) describes the storage
extension and its implementation decisions. Read those decisions alongside the
original text: some initial proposals were deliberately superseded.
[SPEC-dirs.md](SPEC-dirs.md) describes directory policies and accepted compatibility
decisions. [SPEC-web.md](SPEC-web.md) describes the optional read-only web sign-in.
[SPEC-symlinks.md](SPEC-symlinks.md) describes symlinks to files by ID.
[SPEC-edits.md](SPEC-edits.md) describes server-side text edits.
[OSS-AUDIT.md](OSS-AUDIT.md) is a dated preparation report, not a current release
or deployment status page. Release changes belong in [CHANGELOG.md](../CHANGELOG.md).

## Maintaining documentation

Keep the root README focused on basics and one working Getting Started path.
Add repository references for implementation decisions, extension contracts,
resource limits, and invariants that reviewers need. Link to source definitions
for complete DTOs, errors, flags, and schemas instead of maintaining copies.
Keep operational examples close to their files under `examples/`.

When changing behavior, update its technical reference and relevant examples in
the same change. Record deliberate spec changes in SPEC section 21; update the
changelog for compatibility or deployment changes. Keep links to the website at
its root until actual pages exist. Do not add site tooling or a second user
manual to this repository as part of documentation maintenance.
