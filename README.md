# Agore

<p align="center">
  <a href="https://github.com/agore-dev/agore/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/agore-dev/agore/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/agore-dev/agore/releases"><img alt="Release" src="https://img.shields.io/github/v/release/agore-dev/agore"></a>
  <a href="https://github.com/agore-dev/agore/blob/main/go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/agore-dev/agore"></a>
  <a href="https://github.com/agore-dev/agore/blob/main/LICENSE"><img alt="License" src="https://img.shields.io/github/license/agore-dev/agore"></a>
  <a href="https://github.com/agore-dev/agore/actions/workflows/codeql.yml"><img alt="CodeQL" src="https://github.com/agore-dev/agore/actions/workflows/codeql.yml/badge.svg"></a>
</p>

<p align="center"><a href="./README.md">English</a> &middot; <a href="./README.zh-CN.md">&#31616;&#20307;&#20013;&#25991;</a></p>

Unified CLI and plugin manager for the Agore toolchain.

`agore` is the single entry point for the Agore ecosystem:

- It reads and updates the shared `agore.yaml` without disturbing the sections
  owned by other tools (`skill:`, `eval:` and any future top-level keys).
- It installs verified GitHub releases of first-party plugins (`skill`, `eval`)
  and third-party `agore-*` plugins, always checking SHA-256 against the
  release's `checksums.txt`.
- It dispatches `agore <plugin> [args...]` directly to the plugin binary,
  preserving every plugin flag verbatim and replacing the current process on
  Unix with `syscall.Exec`.
- It supports local development workflows with `agore plugin link` without any
  custom environment variables.

## Installation

### Homebrew Cask (macOS and Linux)

```bash
brew install --cask agore-dev/tap/agore
```

### GitHub Actions

```yaml
- uses: agore-dev/setup-agore@v0
```

The action installs `agore` on the runner's `PATH` so later steps (for example
`agore plugin sync`) can use it directly.

### Release binaries

Download the archive for your OS/architecture from the
[GitHub Releases](https://github.com/agore-dev/agore/releases) page, verify it
against `checksums.txt` (and the cosign `.sig`/`.pem` signature), and place
`agore` on your `PATH`.

### Build from source

```bash
git clone https://github.com/agore-dev/agore
cd agore
mise install
mise run build
export PATH="$PWD/bin:$PATH"
agore --help
agore version
```

## Quickstart

```bash
# Create or update agore.yaml with a pinned plugin and install it
agore plugin add skill@0.4 --pin

# Install several plugins at once (without editing agore.yaml)
agore plugin install skill eval@0.2

# Install everything declared in agore.yaml
agore plugin sync

# Run a plugin exactly as if it were installed standalone
agore skill lint --strict
agore eval ci gate

# Inspect state
agore plugin list
agore version
agore doctor
```

## `agore.yaml`

`agore.yaml` is the shared configuration file for the Agore ecosystem. `agore`
discovers it by walking upward from the current working directory, or accepts
an explicit path with `--config <path>`.

```yaml
version: 1
project:
  name: demo
  repository: github.com/acme/demo
workspace:
  base: main
plugins:
  - skill@0.4
  - eval
  - owner/agore-foo@1
skill: # owned by agore-skill; ignored and preserved by agore
  paths:
    - .
eval: # owned by agore-eval; ignored and preserved by agore
  suite: smoke
```

The CLI owns only these top-level keys:

| Key | Description |
| --- | --- |
| `version` | Config schema version (`1`). |
| `project.name`, `project.repository` | Project metadata. |
| `workspace.base` | Base branch for workspace workflows. |
| `plugins` | Ordered list of plugin specs. |

Unknown top-level keys are ignored when loading. `agore plugin add` and
`agore plugin remove` update only the `plugins:` list using `yaml.v3` node
manipulation, so `skill:`, `eval:`, future sections, comments and formatting
are preserved.

## Plugin specifications and versions

```text
skill                      # latest stable release
skill@latest               # latest stable release
skill@1                    # highest stable 1.x.x release
skill@0.4                  # highest stable 0.4.x release
skill@0.4.2                # exact version
skill@v0.4.2               # accepted input; canonicalized to 0.4.2
owner/agore-foo@1          # third-party plugin (subcommand: foo)
```

Official short names:

| Spec | Repository | Binary / subcommand |
| --- | --- | --- |
| `skill` | `agore-dev/agore-skill` | `agore-skill` |
| `eval` | `agore-dev/agore-eval` | `agore-eval` |

Third-party plugins use `<owner>/<repo>`. The binary name defaults to `<repo>`,
following the `agore-<name>` convention: `owner/agore-foo` installs `agore-foo`
and exposes the `foo` subcommand (`agore foo ...`).

Version strings are always written and displayed **canonically without a
leading `v`** (`0.4`, `0.4.2`, `1`), in `agore.yaml`, in managed directory
paths and in CLI output. Inputs tolerate an optional leading `v`, so
`skill@v0.4.2` equals `skill@0.4.2`. Release tags are matched as `v<version>`
with fallback to `<version>` for repositories that do not prefix tags.
Exact versions resolve directly through `/releases/tags/v<version>` (with
fallback to `/releases/tags/<version>`) instead of scanning release pages.

## Managed plugin store

Plugins installed from releases live in the standard data directory:

```text
# Unix
$XDG_DATA_HOME/agore/plugins/<name>/<version>/agore-<name>[.exe]
$XDG_DATA_HOME/agore/plugins/<name>/current -> <version>

# Windows
%LOCALAPPDATA%\agore\plugins\<name>\<version>\agore-<name>.exe
%LOCALAPPDATA%\agore\plugins\<name>\current -> <version>
```

When `XDG_DATA_HOME` is unset, `~/.local/share` is used. On Windows the data
directory is `%LOCALAPPDATA%\agore` (falling back to
`%USERPROFILE%\AppData\Local\agore`), matching `agore-dev/setup-agore`, and the
cache is `%LOCALAPPDATA%\agore\Cache`. Downloaded temporary archives use
`$XDG_CACHE_HOME/agore/downloads` (or `~/.cache/agore/downloads` on Unix,
falling back to the OS temp directory). Linked local plugins and per-version
metadata are stored alongside under the same data directory (`links.json` and
`<version>/metadata.json`).

### Resolution priority

When you run `agore <plugin> [args...]`, the binary is chosen deterministically:

1. **Linked local dev plugin** - a binary registered with `agore plugin link`.
2. **`agore.yaml` constraint** - the highest installed managed version
   satisfying the declared spec (for example `skill@0.4` picks the highest
   installed `0.4.x`). If no managed version matches, `agore` falls back to
   `agore-<plugin>` on `PATH`: unconstrained declarations accept any `PATH`
   binary, while constrained declarations require the binary's `--version`
   output to parse as semver and satisfy the constraint. Otherwise it prints
   an actionable error telling you to run `agore plugin sync` or
   `agore plugin install <spec>`.
3. **Managed latest** - the highest installed managed version of `<plugin>`.
4. **`PATH` fallback** - `agore-<plugin>` (or `agore-<plugin>.exe`) found on
   `PATH`, for Homebrew / mise / manual installs.

Dispatch happens before the root Cobra parser runs, so plugin flags such as
`--help`, `--strict` or `-o` are passed through verbatim. On Unix the plugin
replaces the current process via `syscall.Exec`; on Windows it runs as a child
process forwarding stdin/stdout/stderr and exiting with the child's exact exit
code.

## Commands

| Command | Description |
| --- | --- |
| `agore plugin install <spec...>` | Install one or more plugins from verified releases. |
| `agore plugin add <spec...> [--pin]` | Install plugins and record them in `agore.yaml`; `--pin` writes the exact resolved version without `v`. |
| `agore plugin sync` | Install all plugins declared in `agore.yaml`. |
| `agore plugin update [name...]` | Upgrade named plugins (or all installed managed plugins) to the latest release matching their constraint or latest stable. |
| `agore plugin remove <name...> [--from-config]` | Uninstall managed versions (and linked registrations), remove matching entries from `agore.yaml`; `--from-config` removes every plugin declared in `agore.yaml`. |
| `agore plugin list` | Show installed managed plugins, linked plugins, `PATH` plugins and `agore.yaml` constraints. |
| `agore plugin link <binary-path>` | Link a local `agore-<name>` binary for development (highest priority). |
| `agore plugin unlink <name>` | Remove a linked plugin registration. |
| `agore version` | Print the `agore` version and all discovered plugins with their versions. |
| `agore doctor` | Verify config discovery/validity, the plugin directory, discovered plugins and `GITHUB_TOKEN`/`GH_TOKEN` presence (never prints the value). |
| `agore completion [bash\|zsh\|fish\|powershell]` | Generate shell completion scripts. |
| `agore <plugin> [args...]` | Dispatch to the resolved plugin binary. |

### Local development with `plugin link`

```bash
go build -o bin/agore-hello ./cmd/agore-hello
agore plugin link bin/agore-hello
agore hello --help        # runs bin/agore-hello directly
agore plugin unlink hello
```

Links are stored in the agore data directory, so no custom environment
variables are required.

### Shell completion

```bash
# bash
source <(agore completion bash)
# zsh
agore completion zsh > "${fpath[1]}/_agore"
# fish
agore completion fish > ~/.config/fish/completions/agore.fish
# powershell
agore completion powershell | Out-String | Invoke-Expression
```

`agore __complete ...` and `agore __completeNoDesc ...` requests are forwarded
to the plugin binary when the first argument is a plugin name, so plugin
subcommand flags complete as well.

## Security

Release installation is fail-closed:

- The GitHub Releases API (`https://api.github.com/repos/<owner>/<repo>/releases`,
  `/releases/latest` and `/releases/tags/<tag>`) is queried with
  `Accept: application/vnd.github+json`. Release lists use `per_page=100` and
  follow GitHub `Link` `rel="next"` pagination for up to 5 pages.
- Assets are matched flexibly across OS aliases (`linux`/`Linux`,
  `darwin`/`Darwin`/`macOS`, `windows`/`Windows`) and architecture aliases
  (`amd64`/`x86_64`, `arm64`/`aarch64`), preferring `.tar.gz` on Unix and
  `.zip` on Windows. This supports both `agore-skill_0.4.2_linux_amd64.tar.gz`
  and GoReleaser's `agore-eval_0.4.2_Linux_x86_64.tar.gz`.
- The archive's SHA-256 must match an entry in the same release's
  `checksums.txt`. A missing checksums asset, missing entry, malformed file or
  hash mismatch aborts installation.
- Archives are extracted with path-traversal/zip-slip rejection to a temporary
  file in the target directory, marked executable (`0755` on Unix), and renamed
  atomically into place.
- Release checksums are signed with cosign keyless signing (`.sig` / `.pem`).

## Environment variables

`agore` uses only standard environment variables:

| Variable | Purpose |
| --- | --- |
| `PATH` | Fallback lookup for `agore-<plugin>` binaries and plugin execution. |
| `NO_COLOR` | Respected by the toolchain (the CLI itself emits plain text). |
| `GITHUB_TOKEN` / `GH_TOKEN` | Optional GitHub API token (`Authorization: Bearer`), raising rate limits for installs/updates. |
| `XDG_DATA_HOME` | Base for the managed plugin store on Unix (defaults to `~/.local/share`). |
| `XDG_CACHE_HOME` | Base for the temporary download cache on Unix (defaults to `~/.cache`). |
| `LOCALAPPDATA` / `USERPROFILE` | Base for the data and cache directories on Windows (falling back to the user home directory). |

No custom `AGORE_*` environment variables are used or required.

## Releases

Push a semantic version tag (`vX.Y.Z`) to run GoReleaser via
`.github/workflows/release.yml`. Manual `workflow_dispatch` runs default to a
snapshot dry run (`--snapshot --clean --skip=publish,sign`); set `dry_run=false`
to publish. Release archives contain the binary plus `LICENSE`, `README.md`
and `CHANGELOG.md`, are named `agore_<version>_<os>_<arch>.tar.gz` (`.zip` on
Windows), and are accompanied by `checksums.txt` and cosign keyless signatures
(`.sig` / `.pem`). Publishing also updates the `agore` Homebrew Cask in
`agore-dev/homebrew-tap` using the `HOMEBREW_TAP_TOKEN` secret.

## Development

Everything is pinned in [`mise.toml`](mise.toml). See
[`CONTRIBUTING.md`](CONTRIBUTING.md) for the full contributor workflow.

```bash
mise install
mise run build       # build bin/agore
mise run test        # go test ./...
mise run test:race   # go test -race -cover ./...
mise run ci          # gofmt check + vet + race tests with coverage + build
mise run lint        # gofmt, vet, golangci-lint, actionlint, goreleaser check
```

The test suite mocks the GitHub Releases API with `httptest`, creates real
`.tar.gz` and `.zip` archives, verifies valid and tampered checksums, preserves
unknown `agore.yaml` sections, exercises link/unlink, Windows/Unix path
resolution, constrained and unconstrained `PATH` fallback, exact tag lookup
and multi-page release pagination, and runs a fake `agore-hello` executable to
check verbatim arguments, stdout and non-zero exit-code propagation.

## License

Apache License 2.0 - see [`LICENSE`](LICENSE).
