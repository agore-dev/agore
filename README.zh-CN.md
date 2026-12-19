# Agore

<p align="center">
  <a href="https://github.com/agore-dev/agore/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/agore-dev/agore/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/agore-dev/agore/releases"><img alt="Release" src="https://img.shields.io/github/v/release/agore-dev/agore"></a>
  <a href="https://github.com/agore-dev/agore/blob/main/go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/agore-dev/agore"></a>
  <a href="https://github.com/agore-dev/agore/blob/main/LICENSE"><img alt="License" src="https://img.shields.io/github/license/agore-dev/agore"></a>
  <a href="https://github.com/agore-dev/agore/actions/workflows/codeql.yml"><img alt="CodeQL" src="https://github.com/agore-dev/agore/actions/workflows/codeql.yml/badge.svg"></a>
</p>

<p align="center"><a href="./README.md">English</a> · <a href="./README.zh-CN.md">简体中文</a></p>

Agore 工具链的统一 CLI 与插件管理器。

`agore` 是 Agore 生态的唯一入口：

- 读取并更新共享的 `agore.yaml`，同时不破坏其他工具拥有的配置段（`skill:`、`eval:` 以及未来可能新增的顶层键）。
- 安装经校验的 GitHub Release 一方插件（`skill`、`eval`）及第三方 `agore-*` 插件，始终对照发布中的 `checksums.txt` 校验 SHA-256。
- 将 `agore <plugin> [args...]` 直接分派给插件二进制，原样保留所有插件参数；在 Unix 上通过 `syscall.Exec` 替换当前进程。
- 通过 `agore plugin link` 支持本地开发流程，无需任何自定义环境变量。

## 安装

### Homebrew Cask（macOS 与 Linux）

```bash
brew install --cask agore-dev/tap/agore
```

### GitHub Actions

```yaml
- uses: agore-dev/setup-agore@v0
```

该 Action 会把 `agore` 安装到 runner 的 `PATH` 中，后续步骤（例如 `agore plugin sync`）可直接调用。

### 发布二进制

从 [GitHub Releases](https://github.com/agore-dev/agore/releases) 页面下载对应操作系统与架构的压缩包，对照 `checksums.txt`（以及 cosign `.sig`/`.pem` 签名）完成校验，然后把 `agore` 放入 `PATH`。

### 从源码构建

```bash
git clone https://github.com/agore-dev/agore
cd agore
mise install
mise run build
export PATH="$PWD/bin:$PATH"
agore --help
agore version
```

## 快速开始

```bash
# 创建或更新 agore.yaml，写入固定版本插件并安装
agore plugin add skill@0.4 --pin

# 一次安装多个插件（不修改 agore.yaml）
agore plugin install skill eval@0.2

# 安装 agore.yaml 中声明的全部插件
agore plugin sync

# 像单独安装的插件一样运行
agore skill lint --strict
agore eval ci gate

# 查看状态
agore plugin list
agore version
agore doctor
```

## `agore.yaml`

`agore.yaml` 是 Agore 生态的共享配置文件。`agore` 会从当前工作目录向上逐级查找，也可以通过 `--config <path>` 指定显式路径。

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
skill: # 由 agore-skill 拥有；agore 加载时忽略并在更新时保留
  paths:
    - .
eval: # 由 agore-eval 拥有；agore 加载时忽略并在更新时保留
  suite: smoke
```

CLI 只拥有以下顶层键：

| 键 | 说明 |
| --- | --- |
| `version` | 配置 schema 版本（`1`）。 |
| `project.name`、`project.repository` | 项目元数据。 |
| `workspace.base` | 工作区流程使用的基础分支。 |
| `plugins` | 有序的插件规格列表。 |

加载时会忽略未知的顶层键。`agore plugin add` 与 `agore plugin remove` 使用 `yaml.v3` 节点操作，只更新 `plugins:` 列表，因此 `skill:`、`eval:`、未来新增的配置段、注释与格式都会被完整保留。

## 插件规格与版本

```text
skill                      # 最新稳定版
skill@latest               # 最新稳定版
skill@1                    # 最高的稳定 1.x.x 版本
skill@0.4                  # 最高的稳定 0.4.x 版本
skill@0.4.2                # 精确版本
skill@v0.4.2               # 可接受的输入；规范化为 0.4.2
owner/agore-foo@1          # 第三方插件（子命令：foo）
```

官方短名：

| 规格 | 仓库 | 二进制 / 子命令 |
| --- | --- | --- |
| `skill` | `agore-dev/agore-skill` | `agore-skill` |
| `eval` | `agore-dev/agore-eval` | `agore-eval` |

第三方插件使用 `<owner>/<repo>`。二进制名默认取 `<repo>`，遵循 `agore-<name>` 约定：`owner/agore-foo` 安装 `agore-foo`，并提供 `foo` 子命令（`agore foo ...`）。

版本字符串在 `agore.yaml`、托管目录路径和 CLI 输出中**始终以不带前导 `v` 的规范形式**书写与展示（`0.4`、`0.4.2`、`1`）。输入允许带一个可选的前导 `v`，因此 `skill@v0.4.2` 等价于 `skill@0.4.2`。发布标签优先按 `v<version>` 匹配，对不使用 `v` 前缀的仓库回退到 `<version>`。精确版本会通过 `/releases/tags/v<version>` 直接查询（404 时回退到 `/releases/tags/<version>`），无需翻页扫描发布列表。

## 托管插件存储

从 Release 安装的插件位于标准数据目录：

```text
# Unix
$XDG_DATA_HOME/agore/plugins/<name>/<version>/agore-<name>[.exe]
$XDG_DATA_HOME/agore/plugins/<name>/current -> <version>

# Windows
%LOCALAPPDATA%\agore\plugins\<name>\<version>\agore-<name>.exe
%LOCALAPPDATA%\agore\plugins\<name>\current -> <version>
```

未设置 `XDG_DATA_HOME` 时使用 `~/.local/share`。在 Windows 上数据目录为 `%LOCALAPPDATA%\agore`（回退到 `%USERPROFILE%\AppData\Local\agore`），与 `agore-dev/setup-agore` 保持一致；缓存目录为 `%LOCALAPPDATA%\agore\Cache`。下载的临时压缩包使用 `$XDG_CACHE_HOME/agore/downloads`（Unix 上默认 `~/.cache/agore/downloads`，不可用时回退到系统临时目录）。本地链接插件与逐版本元数据也存放在同一数据目录下（`links.json` 与 `<version>/metadata.json`）。

### 解析优先级

运行 `agore <plugin> [args...]` 时，按以下确定性顺序选择二进制：

1. **已链接的本地开发插件** - 通过 `agore plugin link` 注册的二进制。
2. **`agore.yaml` 约束** - 满足声明规格的最高已安装托管版本（例如 `skill@0.4` 选择已安装的最高 `0.4.x`）。如果没有匹配的托管版本，`agore` 会回退到 `PATH` 中的 `agore-<plugin>`：无约束声明接受任意 `PATH` 二进制；带约束的声明要求该二进制 `--version` 输出可解析为 semver 并满足约束。否则输出可操作的错误，提示运行 `agore plugin sync` 或 `agore plugin install <spec>`。
3. **托管最新版** - 该插件已安装的最高托管版本。
4. **`PATH` 回退** - `PATH` 中找到的 `agore-<plugin>`（或 `agore-<plugin>.exe`），适用于 Homebrew、mise 或手动安装。

分派发生在根 Cobra 解析器运行之前，因此 `--help`、`--strict`、`-o` 等插件参数会原样透传。Unix 上插件通过 `syscall.Exec` 替换当前进程；Windows 上作为子进程运行，转发 stdin/stdout/stderr 并返回子进程的精确退出码。

## 命令

| 命令 | 说明 |
| --- | --- |
| `agore plugin install <spec...>` | 从经校验的 Release 安装一个或多个插件。 |
| `agore plugin add <spec...> [--pin]` | 安装插件并写入 `agore.yaml`；`--pin` 写入不带 `v` 的精确解析版本。 |
| `agore plugin sync` | 安装 `agore.yaml` 中声明的全部插件。 |
| `agore plugin update [name...]` | 将指定插件（或全部已安装托管插件）升级到匹配其约束或最新的稳定版。 |
| `agore plugin remove <name...> [--from-config]` | 卸载托管版本（以及链接注册），并移除 `agore.yaml` 中对应条目；`--from-config` 移除配置中声明的全部插件。 |
| `agore plugin list` | 显示已安装托管插件、链接插件、`PATH` 插件及 `agore.yaml` 约束。 |
| `agore plugin link <binary-path>` | 链接本地 `agore-<name>` 二进制用于开发（最高优先级）。 |
| `agore plugin unlink <name>` | 移除链接插件注册。 |
| `agore version` | 打印 `agore` 版本以及所有已发现插件及其版本。 |
| `agore doctor` | 检查配置发现与有效性、插件目录、已发现插件以及 `GITHUB_TOKEN`/`GH_TOKEN` 是否存在（绝不打印其值）。 |
| `agore completion [bash\|zsh\|fish\|powershell]` | 生成 shell 补全脚本。 |
| `agore <plugin> [args...]` | 分派到解析出的插件二进制。 |

### 使用 `plugin link` 本地开发

```bash
go build -o bin/agore-hello ./cmd/agore-hello
agore plugin link bin/agore-hello
agore hello --help        # 直接运行 bin/agore-hello
agore plugin unlink hello
```

链接信息保存在 agore 数据目录中，因此不需要任何自定义环境变量。

### Shell 补全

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

当第一个参数是插件名时，`agore __complete ...` 与 `agore __completeNoDesc ...` 请求会转发给插件二进制，因此插件子命令的参数也能正确补全。

## 安全

Release 安装采用失败即关闭（fail-closed）策略：

- 使用 `Accept: application/vnd.github+json` 查询 GitHub Releases API（`https://api.github.com/repos/<owner>/<repo>/releases`、`/releases/latest` 与 `/releases/tags/<tag>`）。发布列表使用 `per_page=100`，并沿 GitHub `Link` 头中的 `rel="next"` 最多翻 5 页。
- 资源匹配兼容 OS 别名（`linux`/`Linux`、`darwin`/`Darwin`/`macOS`、`windows`/`Windows`）与架构别名（`amd64`/`x86_64`、`arm64`/`aarch64`），Unix 优先 `.tar.gz`，Windows 优先 `.zip`。同时支持 `agore-skill_0.4.2_linux_amd64.tar.gz` 与 GoReleaser 默认的 `agore-eval_0.4.2_Linux_x86_64.tar.gz`。
- 压缩包的 SHA-256 必须与同一发布中 `checksums.txt` 的条目一致。缺少校验文件、缺少对应条目、文件格式错误或哈希不匹配都会中止安装。
- 解压时拒绝路径穿越与 zip-slip 条目：先写入目标目录中的临时文件，在 Unix 上标记可执行（`0755`），再原子重命名就位。
- 发布校验文件使用 cosign keyless 签名（`.sig` / `.pem`）。

## 环境变量

`agore` 只使用标准环境变量：

| 变量 | 用途 |
| --- | --- |
| `PATH` | 查找 `agore-<plugin>` 二进制并执行插件时的回退路径。 |
| `NO_COLOR` | 工具链遵循的颜色开关（CLI 本身输出纯文本）。 |
| `GITHUB_TOKEN` / `GH_TOKEN` | 可选的 GitHub API 令牌（`Authorization: Bearer`），可提高安装/更新的速率限制。 |
| `XDG_DATA_HOME` | Unix 上托管插件存储的基目录（默认 `~/.local/share`）。 |
| `XDG_CACHE_HOME` | Unix 上临时下载缓存的基目录（默认 `~/.cache`）。 |
| `LOCALAPPDATA` / `USERPROFILE` | Windows 上数据与缓存目录的基目录（回退到用户主目录）。 |

不使用也不需要任何自定义 `AGORE_*` 环境变量。

## 发布

推送语义化版本标签（`vX.Y.Z`）会通过 `.github/workflows/release.yml` 运行 GoReleaser。手动触发 `workflow_dispatch` 默认执行快照演练（`--snapshot --clean --skip=publish,sign`）；设置 `dry_run=false` 才会发布。发布压缩包包含二进制以及 `LICENSE`、`README.md` 与 `CHANGELOG.md`，命名为 `agore_<version>_<os>_<arch>.tar.gz`（Windows 上为 `.zip`），并附带 `checksums.txt` 与 cosign keyless 签名（`.sig` / `.pem`）。发布流程还会使用 `HOMEBREW_TAP_TOKEN` 密钥更新 `agore-dev/homebrew-tap` 中的 `agore` Homebrew Cask。

## 开发

所有工具都固定在 [`mise.toml`](mise.toml) 中。完整贡献流程见 [`CONTRIBUTING.md`](CONTRIBUTING.md)。

```bash
mise install
mise run build       # 构建 bin/agore
mise run test        # go test ./...
mise run test:race   # go test -race -cover ./...
mise run ci          # gofmt 检查 + vet + race 测试与覆盖率 + 构建
mise run lint        # gofmt、vet、golangci-lint、actionlint、goreleaser check
```

测试套件使用 `httptest` 模拟 GitHub Releases API，构造真实的 `.tar.gz` 与 `.zip` 压缩包，验证有效与被篡改的校验和，确认未知 `agore.yaml` 配置段被保留，覆盖链接/取消链接、Windows/Unix 路径解析、带约束与无约束的 `PATH` 回退、精确标签查询及多页发布翻页，并运行假的 `agore-hello` 可执行文件以检查参数原样传递、标准输出以及非零退出码传播。

## 许可

Apache License 2.0 - 详见 [`LICENSE`](LICENSE)。
