# Security Policy

## Supported versions

The project is pre-1.0. Security fixes are provided for the `main` development branch and the latest tagged release line.

| Version | Supported |
| --- | --- |
| `main` (development branch) | :white_check_mark: |
| Latest `v*` tagged release | :white_check_mark: |
| Older releases | :x: (no backports during pre-1.0) |

## Reporting a vulnerability

**Please do not report vulnerabilities in public issues, discussions, or pull requests.**

Report privately through **GitHub Security Advisories** (the *Security* tab, then *Report a vulnerability*):

<https://github.com/agore-dev/agore/security/advisories/new>

Please include what you can of the following:

- The affected component and version/commit (`agore version` output, `main` SHA or tag).
- A minimal reproduction (commands, `agore.yaml` sample and output with secrets redacted).
- Impact and, if known, a suggested fix.
- Your contact for follow-up and your disclosure intentions.

## Response expectations

- **Acknowledgement**: within 72 hours.
- **Triage and severity assessment**: within 7 days.
- **Fix target**: high-severity issues within 30 days; medium within 90 days; low as capacity allows.
- **Disclosure**: coordinated. We confirm the report, develop and test a fix, publish it on `main` and in the next tagged release, and credit the reporter in the advisory and [CHANGELOG.md](CHANGELOG.md) unless anonymity is requested. We will not publish before a fix is available, and we ask you not to publish before we do.

## Scope

In scope:

- The `agore` CLI and its internal packages (`cmd/`, `internal/`).
- Configuration handling of `agore.yaml`, including preservation of sections owned by other tools.
- Plugin resolution, release metadata fetching, checksum verification, archive extraction and installation into the managed store.
- Release artifacts produced by `.goreleaser.yaml` (archives, `checksums.txt`, cosign signatures) and the Homebrew Cask published to `agore-dev/homebrew-tap`.
- CI and release workflows insofar as they can affect the above.

Out of scope:

- Vulnerabilities in third-party plugin binaries or their source repositories.
- The behavior of external tools such as GitHub Actions, Homebrew or mise themselves.
- Vulnerabilities in dependencies that are not reachable from this code; still report them if you believe they are reachable.

## Hardening notes

- Release installation is fail-closed: the archive SHA-256 must match an entry in the same release's `checksums.txt`, and archives with path traversal or absolute paths are rejected before extraction.
- Release archives are published with `checksums.txt` signed by cosign keyless signing (`.sig` / `.pem`).
- CI runs `go vet`, `gofmt` checks and race tests with coverage; dependencies are updated monthly through Dependabot; CodeQL and OpenSSF Scorecard workflows are included.
- `agore` uses only standard environment variables (`PATH`, `HOME`, `XDG_DATA_HOME`, `XDG_CACHE_HOME`, `LOCALAPPDATA`, `USERPROFILE`, `GITHUB_TOKEN`, `GH_TOKEN`, `NO_COLOR`) and never prints token values.

---

Copyright 2026 Agore. Licensed under [Apache-2.0](LICENSE).
