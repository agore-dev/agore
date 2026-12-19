# Contributing to agore

Thanks for your interest in contributing. This document covers the local setup, the quality gates a pull request must pass, and the conventions the project uses.

By participating you agree to the [Code of Conduct](CODE_OF_CONDUCT.md).

## Setup

Everything is pinned in [`mise.toml`](mise.toml): Go, golangci-lint, actionlint and goreleaser. Install mise first, then:

```bash
git clone https://github.com/agore-dev/agore
cd agore
mise install          # installs every pinned tool
go mod download
```

## Build, test, coverage

```bash
mise run build       # go build -trimpath -o bin/agore ./cmd/agore
mise run fmt         # fails if gofmt -l reports any file
mise run vet         # go vet ./...
mise run test        # go test ./...
mise run test:race   # go test -race -cover ./...
mise run ci          # fmt + vet + race tests with coverage + build
```

The same checks run in [`.github/workflows/ci.yml`](.github/workflows/ci.yml), together with `go mod verify`, a cross-compile check for Linux, macOS and Windows, and `goreleaser check`.

## Lint and release checks

```bash
mise run lint        # gofmt check, go vet, golangci-lint, actionlint, goreleaser check
```

Release configuration lives in [`.goreleaser.yaml`](.goreleaser.yaml). It builds static binaries, archive files containing `LICENSE`, `README.md` and `CHANGELOG.md`, `checksums.txt`, cosign keyless signatures and the Homebrew Cask in `agore-dev/homebrew-tap`. Run `goreleaser check` after any change to the release configuration or workflow.

## Branch, commit and PR conventions

- **Branches**: work in a feature branch off `main`; keep it up to date.
- **Commits**: use conventional-commit prefixes matching the changelog groups - `feat:`, `fix:`, `refactor:`, `docs:`, `test:`, `chore:`. Dependency PRs from Dependabot use `chore(deps)` and workflow updates use `chore(ci)`.
- **Pull requests**: use the [pull request template](.github/PULL_REQUEST_TEMPLATE.md); keep one logical change per PR; all checklist items must pass.
- **Actions**: every GitHub Action is pinned to a full commit SHA with a version comment; keep that format when touching workflows.
- **Local commits only**: pushing and creating tags are performed by maintainers.

## Tests are required

- User-facing behavior changes need unit tests (table-driven where possible).
- Bug fixes must include a regression test. The test suite mocks the GitHub Releases API with `httptest`, builds real `.tar.gz` and `.zip` archives, verifies checksums and path-traversal rejection, exercises config preservation, link/unlink, resolution fallback and subprocess dispatch.
- Run `mise run ci` and `mise run lint` before opening a pull request.
- Update [`CHANGELOG.md`](CHANGELOG.md) for user-facing changes.
- Keep `README.md` and `README.zh-CN.md` in sync when user-facing documentation changes. Repository docs, code, comments and tests are written in English; `README.zh-CN.md` is the Simplified Chinese translation of `README.md`.

## Code invariants

- Only the CLI-owned top-level keys (`version`, `project`, `workspace`, `plugins`) may be modified when updating `agore.yaml`; all other sections, comments and formatting are preserved.
- Version strings are canonical without a leading `v` in config, paths and output; inputs tolerate an optional leading `v`.
- No custom `AGORE_*` environment variables are introduced.
- Release installation stays fail-closed: missing checksums, missing entries, malformed data, hash mismatches or unsafe archive entries abort the install.
- The Windows data directory stays aligned with `agore-dev/setup-agore` (`%LOCALAPPDATA%\agore`).

## Code review

Every PR needs at least one maintainer review before merge. Reviewers check behavior, tests, documentation impact and the invariants above.

## Security reporting

Do not open public issues for security vulnerabilities. Follow the coordinated-disclosure process in [SECURITY.md](SECURITY.md) (GitHub private security advisories).

## Code of Conduct

See [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) (Contributor Covenant 2.1).

---

Copyright 2026 Agore. Licensed under [Apache-2.0](LICENSE).
