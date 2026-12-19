# Changelog

All notable changes to `agore` are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.0] - 2026-12-19

This is the initial release of the unified Agore CLI and plugin manager. It
provides one entry point for managing the shared `agore.yaml` configuration,
installing verified plugin releases, linking local development binaries and
dispatching `agore <plugin> [args...]`.

### Added

- **Unified CLI**: Cobra-based `agore` binary with `plugin`, `version`, `doctor` and `completion` built-in commands, plus transparent `agore <plugin> [args...]` dispatch that preserves plugin flags verbatim.
- **Shared `agore.yaml` management**: discovers `agore.yaml` by walking upward from the working directory (or accepts `--config <path>`), owns only `version`, `project`, `workspace` and `plugins`, ignores unknown top-level keys on load, and preserves `skill:`, `eval:`, future sections, comments and formatting when updating `plugins:` through `yaml.v3` node manipulation.
- **Plugin specifications and constraints**: supports official short names (`skill`, `eval`), third-party `<owner>/<repo>` specs and progressive version constraints (`latest`, major, major.minor, exact major.minor.patch). Canonical versions omit a leading `v` in config, paths and output while inputs tolerate one.
- **Verified release installation**: resolves releases through the GitHub Releases API (`GITHUB_TOKEN` or `GH_TOKEN`, `Accept: application/vnd.github+json`), matches assets across OS and architecture aliases, requires a `checksums.txt` entry, and fails closed on missing checksums, malformed data, hash mismatches or archive path traversal before atomically installing an executable into the managed store.
- **Managed store and links**: stores versions under the standard user data directory and registers local development binaries with `agore plugin link <path>` / `agore plugin unlink <name>` without any custom environment variables.
- **Resolution priority**: linked development binary first, then the highest installed managed version matching the declared `agore.yaml` constraint (falling back to a matching `PATH` binary when none is installed), then the highest managed version, then `agore-<plugin>` on `PATH`.
- **Lifecycle commands**: `agore plugin install`, `add` (with `--pin`), `sync`, `update`, `remove` (with `--from-config`), `list`, `link` and `unlink`, all with actionable errors.
- **Diagnostics and completions**: `agore version` reports the CLI build and all discovered plugins with their source; `agore doctor` checks configuration discovery and validity, the plugin directory, discovered plugins and token presence (never printing token values); `agore completion` generates bash, zsh, fish and PowerShell scripts.
- **Release automation**: GoReleaser builds static binaries for Linux, macOS and Windows on amd64 and arm64, publishes archives with `LICENSE`, `README.md` and `CHANGELOG.md`, produces `checksums.txt`, signs it with cosign keyless signing and publishes a Homebrew Cask to `agore-dev/homebrew-tap`.
- **Project standards**: CI workflow with pinned toolchain, formatting, vet, race tests with coverage, cross-compilation and GoReleaser validation; CodeQL and OpenSSF Scorecard workflows; Dependabot; issue and pull request templates; bilingual English and Simplified Chinese README.

### Fixed

- **Windows data and cache directories**: `DataDir` and `CacheDir` now use `%LOCALAPPDATA%\agore` and `%LOCALAPPDATA%\agore\Cache` on Windows (falling back to `USERPROFILE\AppData\Local`), matching `agore-dev/setup-agore`, while Unix systems continue to honor `XDG_DATA_HOME` and `XDG_CACHE_HOME`.
- **`PATH` fallback for declared plugins**: when `agore.yaml` declares a plugin with no installed managed version, `ResolveCommand` now falls back to `agore-<plugin>` on `PATH` for unconstrained declarations and for constrained declarations whose probed `--version` satisfies the constraint, instead of failing for Homebrew, mise or manual installs.
- **Exact-version lookup and release pagination**: `GitHubClient.ResolveRelease` resolves exact versions through `/releases/tags/v<version>` with 404 fallback to `/releases/tags/<version>` in O(1), validating drafts and the parsed tag, and follows GitHub `Link` `rel="next"` pagination for up to 5 pages of 100 releases.
