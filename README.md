# keep-mirrors

一个用 Go 写的终端镜像源管理器。**所有镜像源能力都由 Lua 插件提供**，Go 只负责 TUI、安全沙箱、原子写入、备份与撤销。

pip / npm / cargo / go / flutter / maven / gradle 七个源都只是普通 Lua 文件——它们和用户写的
第三方插件走完全相同的加载路径、沙箱和 Provider 接口：

| id | 生态 | 写什么 |
|---|---|---|
| `pip` | Python | `pip.conf` 托管块 + `PIP_INDEX_URL`；装了 uv / pdm 时一并设 `UV_DEFAULT_INDEX` / `PDM_PYPI_URL` |
| `npm` | Node.js | `.npmrc` 托管块 + `npm_config_registry`（pnpm 读同一份 `.npmrc`） |
| `cargo` | Rust | `.cargo/config.toml` 托管块（三张表协同）+ rustup 的 `RUSTUP_DIST_SERVER` / `RUSTUP_UPDATE_ROOT` |
| `go` | Go | `$GOENV` 托管块（`GOPROXY` / `GOSUMDB`） |
| `flutter` | Flutter / Dart | `PUB_HOSTED_URL` + `FLUTTER_STORAGE_BASE_URL` |
| `maven` | Java / Maven | `~/.m2/settings.xml` 的 `<mirrors>` 托管块；已有的 settings.xml 只插入一条 mirror，其余内容原样保留 |
| `gradle` | Java / Gradle | `~/.gradle/init.d/keep-mirrors.gradle` 初始化脚本：项目仓库之前插入镜像，pluginManagement 与 dependencyResolutionManagement 一并覆盖 |

一个插件管的是一个**工具组**，不是单个命令：Python 有 pip / uv / pdm 三个互相
不读对方配置的安装器，Rust 的 crate 和工具链来自两个不同的主机。选一次方案集，
组内所有成员一起切换；组内某个工具没装就不给它写变量，装了但没对齐则
`status()` 的 note 会说出来（详情页显示为 ⚠ 一行）。

## 为什么是 Lua 插件

加一种新镜像源（比如 gem、conda、deno）不需要改 Go 代码、不需要重新编译：
把 `.lua` 文件放进插件目录即可。pip / npm / cargo / go 本身就是普通插件。

**插件不编译进二进制**，运行时从磁盘加载：

```
%APPDATA%\keep-mirrors\plugins\
├── official\      官方收录，同步更新会整体重写
└── user\          你自己的，km 永不写入，同名覆盖 official
```

`km plugin dir` 打印这两个路径。改磁盘上的文件，下次运行就生效——不用重编译，
这就是后续热重载与从插件库同步的基础。

仓库里的 `internal/plugins/*.lua` 是**种子快照**：首次运行（`official/` 为空）
释放一次，让离线安装可用。之后它不再参与加载，所以改种子只影响新安装的机器。

插件**永远不直接写文件**。它在 `M.plan()` 里返回声明式变更列表
（"我想改这个文件的这个键"），Go 侧负责：先备份 → 给你看 diff → 确认后原子写入。
所以一个写错的插件也改不坏你的配置文件。flutter 完全没有配置文件，
它的镜像就是三个环境变量，同样走这条路径（diff 里一样看得到）。

## 编译与运行

```bash
go build -o km ./cmd/km

./km                 # 打开 TUI
./km list            # 列出所有源和当前状态
./km plan cargo      # 只看 diff，不写入
./km apply cargo --preset=tuna --yes
./km bench cargo     # 测速所有方案集
./km undo            # 撤销上一次应用
./km backups         # 备份列表
./km plugin list     # 已加载的插件
./km plugin show pip # 某个插件的元数据
```

## TUI 按键

打开界面后**方向键**即可操作，不需要记任何字母键：

| 按键 | 作用 |
|---|---|
| `↑` / `↓` | 上下选择镜像源 |
| `←` / `→` | 切换方案集（循环） |
| `Enter` | 暂存方案，进入确认面板 |
| `Enter`（确认面板内） | 确认写入 |
| `Esc` | 取消暂存 / 关闭面板 |
| `o` | 一键选回官方源并进入确认 |
| `Ctrl+Z` | 撤销上一次应用 |
| `t` | 测速 |
| `/` | 过滤（支持中文） |
| `?` | 帮助 |
| `q` | 退出 |

**应用走三步：预览 → 暂存 → 确认。** 平时看到的差异就是预览；`Enter` 暂存后
出现确认面板，列出将写入的每一行和官方默认地址，此时按 `Esc` 随时取消、
再按 `Enter` 才真正写入。误操作到不了磁盘。

**回退官方源**：每个方案集里都有「官方源」，会移除托管块、卸载镜像变量，
回到工具内置默认（面板里会标出官方地址，如 pypi.org / registry.npmjs.org）。
按 `o` 直接进入这一步。之前的手写配置和 keep-mirrors 之外的内容永远不动，
每次应用前还有自动备份（`Ctrl+Z` 撤销、`km backups` 查看历史）。

`j/k/h/l`、`g/G`、`a/u` 这些 vim 风格按键作为别名保留，习惯的人照样能用；
但提示行和帮助页都以前一列为主。`Home`/`End`/`PgUp`/`PgDn` 同样可用。
按 `?` 随时查看完整键位表。

## 安全边界

插件跑在我们进程里，所以能力是显式授予的：

| 机制 | 说明 |
|---|---|
| 文件 | 只能读 `~` 以内的文件，且只读；路径先解析符号链接再比对，越界直接报错 |
| 标准库 | 只开 `base`/`string`/`table`/`math` + 裁剪版 `os`（仅 clock/date/difftime/getenv/time） |
| 禁用 | `io.*`、`os.execute/exit/remove/rename/setenv/tmpname`、`dofile`、`loadfile`、`load`、`loadstring`、`require`、`debug`、`collectgarbage` |
| 超时 | 每次调用带 deadline（10 秒），VM 在指令边界检查，死循环会被强杀 |
| 内存 | 单插件 64 MB 硬上限 |
| 进程 | `km.exec.run` 只允许白名单可执行文件，且带超时 |
| 网络 | 只有 `km.http.get`，且仅 http/https |
| 权限 | 只写用户级配置，永不碰 `/etc` 或系统注册表 |

## 目录结构

```
keep-mirrors/
├── cmd/km/            # 入口（TUI + 无头子命令）
├── internal/
│   ├── paths/         # ~ 解析、应用数据目录、插件目录、home 边界检查
│   ├── fsutil/        # 原子写（tmp → fsync → rename）、模式保持
│   ├── marker/        # 托管块编辑器：# >>> keep-mirrors:pip >>> ... <<< <<<
│   ├── config/        # INI / TOML / KV / YAML 的最小渲染（读回在插件）
│   ├── env/           # 环境变量：Windows HKCU + 广播；POSIX profile 块
│   ├── core/          # Plan / Diff / Apply / Backup / Undo
│   ├── provider/      # Provider 接口与 Meta（与 Lua 契约 1:1 对应）
│   ├── engine/        # gopher-lua 沙箱、km.* API 绑定、插件加载与播种
│   ├── plugins/       # 官方插件种子快照（embed，首次运行才用到）
│   ├── registry/      # 已加载插件的集合
│   ├── app/           # 状态机（TUI 与无头模式共用）
│   └── tui/           # bubbletea 界面
```

## 配置写入方式

所有写入都放在**托管块**里，块外内容一字不动：

```ini
# >>> keep-mirrors:pip >>>
[global]
index-url = https://pypi.tuna.tsinghua.edu.cn/simple
trusted-host = pypi.tuna.tsinghua.edu.cn
# <<< keep-mirrors:pip <<<
```

第二次写入 = 整块替换，幂等。撤销时整块摘除。你的注释、手写配置、工具自有格式全部保留。

**恢复官方源 = 摘除整块**，不是写空值：`registry=` 让 npm 每次安装报
`ERR_INVALID_URL`，空值是无效配置而不是默认值。`--preset=official` 就是把
托管块从文件里干净地拿掉，工具回到内置默认行为。

不是所有配置文件都是 `key = value`。Maven 的 `settings.xml` 与 Gradle 的
初始化脚本用 `syntax = "raw"` 把正文原样交给托管块，再用 `before` / `after`
指定插入位置——Maven 的 `<mirror>` 必须落在 `<mirrors>` 里、并且排在用户已有
条目之前（Maven 只取第一个匹配的 mirror），Gradle 则要写进以 `//` 注释的
Groovy 文件。块外的内容、文件本身的格式和用户自己的 mirror 一样原样保留。

Gradle 的 wrapper 下载地址（`gradle/wrapper/gradle-wrapper.properties` 里的
`distributionUrl`）是每个项目自己的，没有全局设置，这个插件不碰它（Maven
wrapper 的 `maven-wrapper.properties` 同理）；它管的是依赖、插件和设置级的仓库。

## 状态与备份

```
%APPDATA%\keep-mirrors\            （POSIX: ~/.config/keep-mirrors）
├── backups/<时间戳>/     # 每次 apply 前自动快照（原文件 + 原环境变量）
│   └── manifest.txt     # 记录改了什么、环境变量原值是什么
└── plugins/
    ├── official/        # 官方插件，同步会整体重写
    └── user/            # 你自己的，km 永不写入，同名覆盖 official
```

## 插件开发

见 [docs/plugin-contract.md](docs/plugin-contract.md)。最短可用插件：

```lua
local M = {}
M.id, M.title, M.category = "demo", "Demo", "tool"
M.presets = { { id = "a", label = "A", opts = { url = "https://example.com" } } }
M.settings = { { key = "url", type = "string", label = "URL", default = "" } }

function M.status(ctx) return { installed = true, current = "", healthy = true } end
function M.plan(ctx, opts)
  return { changes = {
    { kind = "env", name = "DEMO_URL", value = opts.url or "" },
  } }
end
return M
```

## 当前状态

已完成：Lua 沙箱与契约、pip / npm / cargo / go / flutter / maven / gradle 七个插件、托管块写入、
备份撤销、环境变量（Windows HKCU + POSIX profile）、测速、TUI、无头 CLI、
插件目录分离（official / user）、首次运行播种、热重载、**从插件分支同步**。

热重载：TUI 每秒检查一次插件目录，保存文件后界面会自动用上新版本，不用重启。
用官方插件请复制到 `user/` 再改——`official/` 会被同步整体重写。

插件同步：

```bash
km plugin sync --dry-run   # 先看远端有没有更新
km plugin sync             # 拉 plugins 分支的最新插件
```

官方插件在 `plugins` 分支上独立演化，不受发版节奏约束。同步走 `git ls-remote`
和 raw URL，**不需要 token，也不消耗 GitHub API 配额**。写入前逐个编译校验，
任何一个不兼容就整批拒绝，不会留下半个可用的插件集。

## 发版

打 tag 就会出包，不用手工编译任何平台：

```bash
git tag v1.2.0
git push origin master --tags
```

[.github/workflows/release.yml](.github/workflows/release.yml) 干三件事：

1. **verify** —— ubuntu 和 windows 两个 runner 各跑一遍 `go build` / `go vet` /
   `go test` / `gofmt`，再拿 `internal/plugins/PROVENANCE` 和 `plugins` 分支的 HEAD
   比对。种子没 stamp、或者 stamp 之后插件分支又往前走了一步，这里直接红。发一个
   插件落后的包，比不发更糟。
2. **build** —— 交叉编译 6 个目标（linux / darwin / windows × amd64 / arm64），
   产出 `km-<版本>-<os>-<arch>.zip`（Windows）或 `.tar.gz`，包里是二进制和
   README。linux/amd64 那份会真的执行一次 `km version`，确认它记录的 revision
   就是这个 tag 指向的提交。
3. **release** —— 汇总出 `SHA256SUMS`，建 GitHub Release 并附上全部产物。
   `v1.2.0-rc1` 这样的 tag 自动标成 prerelease。

第一次不必造真 tag 也能验证流水线：工作流带 `workflow_dispatch`，手动触发只跑
verify 和 build，`release` 一步有 `if` 守卫，不会误发版。

> 首次使用前确认仓库 Settings → Actions → General → Workflow permissions 是
> 「Read and write permissions」，否则 `gh release create` 没有写权限。

计划中：

- 本地导入：`km plugin import <path>`
- 更多源（gem / conda / apt / docker / pnpm / deno）、
  方案集一键切换、命名快照导入导出

## 文档

| 文档 | 内容 |
|---|---|
| [docs/architecture.md](docs/architecture.md) | 分层、数据流、安全模型、已知故障模式、平台差异、演进预留 |
| [docs/plugin-contract.md](docs/plugin-contract.md) | 插件契约 v1：元数据、三个函数、change 类型、`km.*` API、沙箱限制、排错表 |
| [AGENTS.md](AGENTS.md) | 给 AI agent 的工作指引：硬约束、真实踩过的坑、加新源的步骤、提交前自查 |

> **注意**：仓库里的 `internal/plugins/` 是**种子快照**，不是运行时来源。
> 它只在首次运行（`official/` 为空）时释放一次；之后改它不会影响已经播种过的
> 机器。要改当前行为，直接编辑 `%APPDATA%\keep-mirrors\plugins\` 下的文件，
> 或把改好的插件放进 `user/` 以免被同步覆盖。
