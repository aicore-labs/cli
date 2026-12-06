# aiext

Agent Studio 扩展的开发工具。所有校验都直接复用
[`github.com/aicore-labs/ext`](https://github.com/aicore-labs/ext)
（`install` / `manifest` / `bundle` / `signature`），CLI 只负责参数解析、输出格式与
退出码，因此**开发目录、zip 与宿主三处的校验规则始终一致**。

## 安装

`aiext` 是 Go 单文件可执行程序。可以直接下载最新 Release 的预编译二进制，也可以用 Go
从源码安装。运行时 `aiext create` 需要 Node.js 与 `npx`（通过 `npx` 运行
`create-vite@latest`；Node 版本需满足 create-vite 的 `engines` 要求）。

### 预编译二进制

从 [Releases](https://github.com/aicore-labs/cli/releases) 下载对应平台的
`aiext_<version>_<os>_<arch>`（Windows 为 `.exe`），重命名为 `aiext` 后放进 PATH：

```bash
chmod +x aiext_<version>_linux_amd64
mv aiext_<version>_linux_amd64 ~/.local/bin/aiext
```

macOS 首次运行如被 Gatekeeper 拦截，可执行 `xattr -d com.apple.quarantine aiext`。
每个 Release 附带 `checksums.txt`（SHA-256）。

### go install

要求 Go 1.26+：

```bash
go install github.com/aicore-labs/cli/cmd/aiext@latest
```

`@latest` 会取最新 tag；仓库没有 tag 时可显式写 `@main`。

二进制按包路径最后一段命名，因此会直接安装为 `aiext`，位于
`$(go env GOPATH)/bin`（设置了 `GOBIN` 时为 `$(go env GOBIN)`）。确保该目录在
PATH 中即可。

### 从克隆构建

```bash
git clone https://github.com/aicore-labs/cli.git
cd cli
go build -o aiext ./cmd/aiext     # Windows: go build -o aiext.exe ./cmd/aiext
```

把二进制加入 PATH，例如：

```bash
# macOS / Linux
install -m 0755 aiext /usr/local/bin/aiext   # 或 ~/.local/bin

# Windows PowerShell
New-Item -ItemType Directory -Force "$env:USERPROFILE\bin" | Out-Null
Move-Item aiext.exe "$env:USERPROFILE\bin\aiext.exe" -Force
# 再把 %USERPROFILE%\bin 加入用户 PATH，并重开终端
```

验证安装：

```bash
aiext --help
aiext --version
```

更新：下载新 Release，或 `git pull && go build -o aiext ./cmd/aiext`；用 `go install` 时
换用新的版本号重新执行。

## 命令

| 命令 | 作用 | 主要参数 |
|---|---|---|
| `create [dir]` | 创建扩展；交互选择模板，或用 `--template`/`--ui` 全非交互 | `--id`、`--name`、`--version`、`--template`、`--ui`、`--ui-arg`、`--install`、`--start`、`--sdk auto\|local\|registry\|github`、`--sdk-root` |
| `dev [dir]` | 开发入口：默认构建进程、启动 UI dev server 并写入 `ui.devUrl`；`--bridge` 常驻进程调试；`--once` 执行一次调用；`--list` 只列方法 | `--bridge`、`--once`、`--list`、`--method`、`--params`/`--params-file`、`--timeout`、`--command`、`--pretty`、`--watch`、`--build`、`--no-build`、`--data-dir` |
| `check [dir\|zip]` | 校验清单与包内文件布局，并打印摘要 | `--json`、`--quiet` |
| `types [dir\|zip]` | 从清单生成 TS/Go/Python 类型与常量（规则见 `typed-sdk.md`） | `--lang ts\|go\|python`、`--out`、`--package`、`--check` |
| `pack [dir]` | 构建、校验后写出确定性 zip（默认 `<dir>/dist/<id>-<version>.zip`），并在写完回读校验 | `-o`、`--ignore`、`--build`、`--no-build`、`--sign`、`--json` |
| `sign [dir\|zip]` | 为包写入 `signature.json`；`--init-key` 生成 Ed25519 私钥 | `--key`、`--publisher`、`--key-id`、`--init-key`、`--out` |

所有 `[dir|zip]` 都可以省略，缺省为当前目录。

退出码：

| 码 | 含义 |
|---|---|
| `0` | 成功 |
| `1` | 校验失败或业务失败（清单非法、包不合法、密钥不可用等） |
| `2` | 参数或用法错误（缺少参数、未知子命令、未知选项） |

`check --json` 和 `pack --json` 只向 stdout 写入一份 JSON；人类可读进度与警告走
stderr。`dev --bridge` / `dev --once` 的 stdout 是逐帧 JSONL，`--pretty` 只改变
缩进；默认宿主开发模式只输出人类可读的进度。

### 命令迁移

旧命令已直接移除，不提供别名（扩展 wire protocol 仍是 as-ext v1，未改动）：

| 旧 | 新 |
|---|---|
| `aiext run [dir] --method ...` | `aiext dev [dir] --once --method ...` |
| `aiext run [dir] --list` | `aiext dev [dir] --list` |
| `aiext keygen [--out ...]` | `aiext sign --init-key [--out ...]` |
| `aiext version [--json]` | `aiext --version [--json]` |
| `aiext help <command>` | `aiext <command> -h` |

## 配置

`.aiext.json` 放在包根或任意祖先目录，就近生效：

```json
{
  "sdk": {
    "source": "auto",
    "root": "../sdks"
  },
  "sign": {
    "key": "keys/acme.pem",
    "publisher": "acme",
    "keyId": "k1"
  }
}
```

- 优先级：**flag > 环境变量 > 最近的 `.aiext.json` > 默认值**。
- 配置内的相对路径相对于 `.aiext.json` 所在目录解析。
- 未知字段或 JSON 错误会直接失败，避免拼写错误静默生效。
- `.aiext.json` 是内置忽略文件，绝不会进入 zip。
- 环境变量：`AIEXT_SDK_SOURCE`、`AIEXT_SDK_ROOT`、`AIEXT_KEY`、
  `AIEXT_PUBLISHER`、`AIEXT_KEY_ID`。

查找起点：`pack`/`sign` 等已有包从 manifest 所在目录开始；`create` 从目标目录的
父目录开始；对 zip 签名时从 zip 所在目录开始。

## create

交互模式：先选扩展模板，再由 create-vite 选择 UI 框架/变体。

```bash
aiext create <dir> --id com.example.demo
```

非交互模式（CI、脚本）：同时给出 `--template` 和 `--ui`，不再需要真实终端。

```bash
aiext create my-ext --template node --ui react-ts \
  --id com.example.my-ext --sdk local
```

模板（`templates/`）：`remote-ui`、`ui-server`、`node`、`python`、`go`。
模板只提供 `manifest.json`、`.extensionignore` 与运行时文件；UI 工程一律由
[`create-vite`](https://github.com/vitejs/vite/tree/main/packages/create-vite)
生成（使用 `create-vite@latest`，要求 `npx` 与满足其 `engines` 的 Node.js）。

- `--id` 可省略：从目录名清洗得到（小写、非法字符换成 `-`）；无法得到合法 id 时
  必须显式传入。`--name` 默认取 `--id`。
- `--ui` 透传给 create-vite 的 `--template`（如 `react-ts`、`vue-ts`）。非交互
  路径会先在临时目录完成脚手架，再移动文件并改写 `package.json.name`，避免
  create-vite 因目录名不合法而弹出提示。
- `--ui-arg` 透传 create-vite 的额外 boolean 参数（可重复），例如
  `--ui-arg=--eslint --ui-arg=--devtools`。`--template`、`--immediate`、
  `--interactive`、`--overwrite` 由 aiext 管理，不能透传。
- 交互模式保留 create-vite 的完整选择（framework/variant、custom starter、
  linter、DevTools）；scaffold 阶段始终不安装依赖、不启动 dev server。
  生成完成后再选择 `npm install` / 安装并开始开发，或用 `--install` / `--start`
  直接指定；`--start` 对 bundled 模板执行 `aiext dev`。python 模板的安装步骤
  还会创建 `.venv` 并安装 `aicore-py-sdk` 与 `requirements.txt`。
- `--python <exe>` 指定 python 模板建 `.venv` 用的基础解释器；不传时依次尝试
  `AIEXT_PYTHON`、`python`、`py`。解释器版本必须满足清单的
  `runtime.constraint`。
- 脚手架始终在 `<dir>/aiext-scaffold` 中执行，成功后移动到目标目录；失败或
  取消不会留下半成品。
- `--sdk` 默认 `auto`：python 模板默认使用 GitHub Release wheel；其它模板从
  当前目录向上查找含 SDK 检出的 `sdks/`，找到就用本地依赖，找不到回退到
  registry 版本。`--sdk local` 强制本地，`--sdk registry` 强制 PyPI，
  `--sdk github` 强制 python 模板使用 GitHub Release wheel；`--sdk-root`（或
  `sdk.root`）显式指定检出根目录，指定后使用本地依赖。
- `--sdk github` 只支持 python 模板：`requirements.txt` 写入
  `aicore-py-sdk @ https://github.com/.../aicore_py_sdk-0.1.1-...whl`，并生成
  `process/SDK_GITHUB.md`。这是 python 模板的默认来源，适合 PyPI 尚未发布时使用。
- `--sdk registry` 时，`node` 的 `@aicore-labs/node-sdk` 与 `python` 的 `aicore-py-sdk`
  尚未发布，会给出警告。
- `--sdk local` 时：`@aicore-labs/ui-sdk` 改为 `file:<abs>/ui-sdk`；`node` 同时
  改写 `@aicore-labs/node-sdk`；`go` 给 `go.mod` 追加 `replace`；`python` 写入
  `process/SDK_LOCAL.md`，并把解析后的来源写进项目 `.aiext.json`，供后续
  `aiext dev` 重建 `.venv`。`.aiext.json` 含本机 SDK 路径，已加入生成的
  `.gitignore`。
- 已生成的 python 项目改用本地 SDK：把 `.aiext.json` 的 `sdk.source` 改为
  `local`，或用 `AIEXT_SDK_SOURCE=local`（配合 `AIEXT_SDK_ROOT` 或 `sdks/`
  检测）运行 `aiext dev`；来源变化后会自动重装 `.venv` 里的 `aicore-py-sdk`。
- 生成后用 `manifest.Parse`（宿主同一套规则）校验清单。目标目录必须不存在或为
  空；本次创建的目录在失败时会被删除，不留半成品。
- extensionize 补丁：
  - `package.json` 加 `@aicore-labs/ui-sdk`；`node` 另加
    `@aicore-labs/node-sdk`、`typescript`、`@types/node`；
  - `build` 改为 `vite build --base=./ --outDir=ui --emptyOutDir`
    （保留 create-vite 原有的 `tsc`/`vue-tsc` 前置步骤；`node` 串联
    `build:process` 与 `build:ui`）；
  - 写入 `src/extension.ts`（JS 模板为 `src/extension.js`）包装 `connect()`；
  - Go 模板不再生成 `build.ps1` / `build.sh`：`aiext dev` 用 `go build` 编译
    进程，`aiext pack` 同时构建进程与 UI；
  - React / Vue 工程（按 `package.json` 依赖识别）用可运行的示例页覆盖
    `src/App.tsx|jsx|vue`：连接状态、宿主主题、storage 计数、`notify` 与
    `window.popout` / `dock`；其它框架保留 create-vite 默认页面；
  - 生成扩展专用的 `README.md` 与 `.extensionignore`。

### UI 约定

- `manifest.json` 不随框架变化：`bundled` + `load: server` + `entry: ui/index.html`
  （`remote-ui` 除外）。
- create-vite 交互列表里的 custom starter（Nuxt、React Router、SvelteKit 等）
  仍然可选，但 aiext 只打包标准 Vite 工程；非 Vite 产物会在 extensionize
  阶段明确报错。
- `remote-ui` 保持 `ui.type: remote`：构建产物 `ui/` 由你部署到 `ui.url` 的 HTTPS
  origin，zip 里只打 `manifest.json`。
- 顺序：`aiext dev`（按需自动 `npm install`、python 项目还会创建 `.venv` 并
  安装 Python 依赖）→ `aiext pack`；`pack` 会构建进程和 UI，再校验并打包。
  只有需要单独查看 UI 构建产物时才运行 `npm run build`。
- 开发：`aiext dev` 一条命令完成进程构建、UI 依赖安装、Python venv 准备、
  Vite 启动和 `ui.devUrl` 写入；Ctrl+C 退出时恢复 `manifest.json`。
- 只调进程：`aiext dev --bridge` 常驻独立进程，`aiext dev --once` 一次性调用。
- 开发目录由宿主自动监听，不再需要手动开关。
- 宿主 CSP 为 `script-src 'self'`：不能引用 CDN、不能内联脚本、Vue 必须用预编译
  SFC（runtime compiler 的 `new Function` 会被拦）；外部 API/WebSocket 需写入
  `permissions.network`（支持 `http(s)://` 和 `ws(s)://`）。
- 需要带类型的 UI 客户端时执行
  `aiext types --lang ts --out src/extension-types.ts`。

`create` 的退出码：非交互终端缺少 `--template`/`--ui`、非法
`--template`/`--sdk`/`--ui-arg` 为 `2`；id 非法、目标目录非空、SDK 缺失、
create-vite 失败或产物不是 Vite 工程为 `1`。

## dev

```bash
aiext dev [dir] [--bridge] [--once] [--list] [--method echo] \
  [--params '{"value":"hi"}'] [--params-file params.json] [--timeout 10s] \
  [--command "python main.py"] [--pretty] [--watch] \
  [--build <command>|--no-build] [--data-dir .aiext/data] [--python <exe>]
```

默认是宿主开发模式：`aiext dev` 负责把工程准备成宿主可直接加载的开发目录。

1. python 项目确保 `.venv` 存在，并安装 `aicore-py-sdk` 与 `requirements.txt`。
2. 缺少 `node_modules` 时执行 `npm install`。
3. 构建进程（Go/Node 自动识别，`--build` / `--no-build` 可覆盖）。
4. 缺少 `ui.entry` 时先构建一次 UI（宿主安装开发目录时仍会校验入口文件）。
5. 启动 Vite：`npm run dev -- --host <host> --port <port> --strictPort`。
6. 在 `manifest.json` 写入 `ui.devUrl`（默认 `http://127.0.0.1:5173`），
   退出时恢复原文件。
7. 打印宿主开发目录路径、进程二进制路径和下一步操作。

宿主自己启动扩展进程，因此默认模式不会额外拉起 `extension.exe`。把命令打印的
目录加入宿主的开发目录后，UI 走 Vite，进程由宿主管理。进程源码变化时 `dev`
会重新构建二进制；宿主 devlink 监听 `bin/`，会重启扩展。Ctrl+C 停止 Vite 并
恢复 `manifest.json`。

`--bridge` 回到独立进程调试模式：发送 `initialize` 后持续输出帧，监听
`manifest.json` 与进程源码，变化后重启；`--once` 退化为一次性的
`initialize → 可选调用 → $/shutdown`。调试时请在宿主里停用同一扩展，避免宿主
自动启动的进程与 `--bridge` 启动的进程同时消费桥接。

| `runtime.kind` | 命令 |
|---|---|
| `python` | 优先 `<dir>/.venv` 内的解释器；没有时用 `python <entry>`，Windows 上先 `python` 再 `py` |
| `node` | `node <entry>` |
| `binary` | `<entry>`，`${os}` / `${arch}` / `${exe}` 按当前平台替换；`go.mod` + `process/` 时自动 `go build` |
| `system` | 包内存在的 `entry` 路径，否则当成 PATH 命令名 |
| 任意 | `--command` 覆盖（支持引号，例如 `--command "python main.py"`） |

- `--bridge`：使用独立进程调试模式，不启动 UI dev server，也不写
  `ui.devUrl`。不能与 `--once` / `--list` 同用。
- `--list`：只读取清单并列出 `process.bridge.methods`，不启动进程。
- `--once`：一次性执行；`--method`、`--params`、`--params-file`、`--timeout`
  只在这个模式下生效。`--method` 必须配合 `--once`。
- `--params-file`：从文件读取 JSON；传 `-` 从 stdin 读取。不能与 `--params` 同时使用。
- `--pretty` / `--command` / `--data-dir`：只在 `--bridge` / `--once` 下可用。
- `--pretty`：缩进每一帧 JSON；默认输出紧凑 JSONL。
- `--watch`：默认开启。宿主模式监听 `manifest.json` 与进程源码并重新构建；
  `--bridge` 监听后重启进程。忽略 `node_modules`、`dist`、`build`、`bin`、
  `__pycache__`、`.venv` 等；传 `--watch=false` 关闭。
- 自动构建：`binary` 且存在 `go.mod` + `process/` 时执行
  `go build -trimpath -o <entry> ./process`；`node` 且 `package.json` 有
  `build:process` 时执行 `npm run build:process`；`python` / `system` 跳过。
- `--build`：覆盖自动构建命令。宿主模式在源码变化后重新构建；`--bridge`
  在重启前构建。非 binary 运行时构建失败会保留当前进程；binary 在 Windows
  下会先停进程再构建，避免可执行文件被占用。
- `--no-build`：跳过自动构建，使用已有进程二进制。与 `--build` 互斥。
- `--data-dir`：持久化数据目录；缺省使用临时目录并在退出时删除。
- `--python <exe>`：python 项目缺少 `.venv` 时用来创建环境；默认按
  `AIEXT_PYTHON` / `python` / `py` 查找。
- python 项目在启动前会确保 `.venv` 存在并安装 `aicore-py-sdk` 与
  `requirements.txt`；依赖没变化时通过 `.venv/.aiext-python-env.json` 跳过 pip。
- 环境：继承当前环境，再叠加 `process.env`、venv 的 `VIRTUAL_ENV`/`PATH`、
  `AGENT_STUDIO_EXTENSION_ID/ROOT/VERSION/DATA` 与
  `AGENT_STUDIO_EXTENSION_TOKEN`（每次启动随机 hex）。工作目录为
  `process.cwd` 或包根。

一次性流程：

1. 发送 `initialize` 通知；
2. 有 `--method` 时发送 `id=1` 请求，逐帧打印；收到应答即返回，应答带 `error`
   （如未知方法 `-32601`）时退出码 `1`；
3. 发送 `$/shutdown`、关闭 stdin，最多等 5 秒，超时结束整个进程树；
4. `--timeout` 内没有任何应答则退出码 `1`。

常驻流程按 `Ctrl+C` 结束：先发 `$/shutdown`，等待进程退出，超时后结束整个进程树。

## check

```bash
aiext check [dir|zip] [--json | --quiet]
```

成功时打印 id/name/version/kind/ui.type/runtime/process/agent tools/permissions；
失败时逐条打印问题。`check` 走 `install.InspectDir` / `install.Inspect`，覆盖
manifest、`ui.entry`、`icon` 与包内文件布局。

`--json` 输出：

```json
{
  "target": ".",
  "ok": true,
  "id": "com.example.demo",
  "name": "Demo",
  "version": "0.1.0",
  "kind": "ui",
  "manifest": { }
}
```

清单非法时省略 `manifest`，并在 `problems` 中给出逐条问题。`--quiet` 只压掉成功
输出，错误仍写 stderr；`--json` 与 `--quiet` 互斥。

## types

```bash
aiext types [dir|zip] --lang ts|go|python [--out <path>] [--package <name>] [--check]
```

按 `typed-sdk.md` 协议（冻结契约，见 core 仓库 `spec/protocol/`）从 `manifest.json`
生成类型与常量；不执行扩展进程，也不生成任何网络/IO 代码。该命令的 flag 与输出
格式保持不变。

| 参数 | 行为 |
|---|---|
| `--lang` | 必填：`ts` → `extension-types.ts`、`go` → `types_gen.go`、`python` → `_types.py` |
| `--out` | 文件路径或已存在的目录（目录会拼接规范文件名）；缺省写 stdout |
| `--package` | 仅 Go：合法的小写 Go 标识符，缺省 `exttypes` |
| `--check` | 必须配合 `--out`：生成到内存后逐字节比较，**不写盘** |

`--check` 的退出码：一致 `0`；内容漂移 `1`（stderr 打印首个差异行号与差异行数）；
文件不存在 `1`（提示去掉 `--check` 重新生成）。

生成规则要点：

- 方法与事件按名称排序，对象属性按 key 排序，输出对 git diff 稳定。
- 文件头固定包含 `Code generated by aiext. DO NOT EDIT.`；Go 输出会先经过
  `gofmt`，并保证该标记位于 `package` 之前。
- Schema 缺失或使用 `$ref` / `oneOf` / `anyOf` / `allOf` 时降级为
  `unknown` / `any` / `Any`；字段名不是合法标识符时按契约降级。
- 清单非法时退出 `1`，且不会写入半成品文件（先写临时文件再改名）。

## 打包规则

```bash
aiext pack [dir] [-o <zip|dir>] [--ignore <file>] [--build <command>|--no-build] [--sign] [--json]
```

- 对目录目标，默认先构建进程和 bundled UI：Go 执行 `go build`，Node 执行
  `build:process`，UI 执行 `build:ui`（没有则 `build`）。`--no-build` 跳过，
  `--build` 覆盖进程构建命令；zip 目标不构建。
- `-o` 省略时写**包根**下的 `dist/<id>-<version>.zip`（在包目录内执行时就是
  `./dist/...`）；指向已存在目录或以 `/` 结尾时，自动拼接规范文件名。显式
  `-o` 的相对路径仍按当前目录解析。
- 清单必须位于包根目录，或位于**唯一**的顶层目录（与 `install.LoadManifest`
  一致）。此时以清单所在目录作为打包根，产物里的 `manifest.json` 始终位于 zip 根。
- 构建完成后先用 `install.InspectDir` 校验；写完后用 `install.Inspect` 回读
  校验，任一步失败都会删除产物，不会留下半个 zip。
- 内置忽略：`.git/`、`node_modules/`、`.venv/`、`venv/`、根级 `dist/`、根级
  `keys/`、`.DS_Store`、`*.log`、`.extensionignore` 自身、`.aiext.json`。
- python 包的 `requirements.txt` 会随包分发；宿主首次启动时把它安装到扩展数据
  目录的 venv。项目 `.venv/` 永远不入包。
- 输出 zip 位于包目录内时会被自动排除；默认 `dist/` 整体忽略，避免把旧产物
  打进新包。`process/dist/` 这类嵌套目录不受影响。
- `--sign` 时当前私钥即使放在包内（例如包根的 `signing.pem`）也会被排除，绝不
  进入 zip；即使没有加 `--sign`，配置或环境变量指向的私钥同样不会入包。
- 包内出现任何符号链接或特殊文件都会直接报错，避免把包外内容打进 zip。
- 确定性输出：路径排序、固定时间戳 `1980-01-01T00:00:00Z`、deflate 压缩、
  权限位固定 `0644`。同一目录多次打包字节完全一致。
- `--json` 输出 `{target, ok, id, version, out, files, signed}`；校验失败时
  `{target, ok:false, problems}`。

### `.extensionignore`

放在包根目录，`--ignore <file>` 可再追加一个文件（两者合并）。只支持以下子集：

| 写法 | 含义 | 示例 |
|---|---|---|
| `# 注释`、空行 | 忽略 | `# build output` |
| 以 `/` 开头 | 只匹配包根的该相对路径 | `/index.html`（不排除 `ui/index.html`） |
| 含 `/` 且不以 `/` 结尾 | 精确匹配相对路径 | `notes/DRAFT.md` |
| 以 `/` 结尾 | 目录前缀，排除该目录下全部内容 | `dist/` |
| 不含 `/` | 用 `path.Match` 匹配文件或目录的基本名 | `*.tmp`、`Thumbs.db` |

不支持 `**`、`!` 取反和跨行语义；含 `/` 的写法不做通配。
基本名通配直接作用在文件名上，所以 `*.tmp` 会忽略任意层级的 `.tmp` 文件。
`path.Match` 语法错误（例如 `[unclosed`）会让打包失败而不是静默忽略。

## 签名与密钥

签名的对象是**包内文件树摘要**，不是 zip 字节；`signature.json` 自身不参与摘要。
签名参数按 **flag > 环境变量 > `.aiext.json`** 解析：

| 参数 | flag | 环境变量 | 配置键 |
|---|---|---|---|
| 私钥 | `--key` | `AIEXT_KEY` | `sign.key` |
| publisher | `--publisher` | `AIEXT_PUBLISHER` | `sign.publisher` |
| key id | `--key-id` | `AIEXT_KEY_ID` | `sign.keyId` |

1. 生成密钥（默认 `keys/ed25519.pem`，拒绝覆盖已存在的文件）：

   ```bash
   aiext sign --init-key
   # 或指定路径
   aiext sign --init-key --out keys/acme.pem
   # public key (base64): ...
   ```

2. 把公钥登记到宿主信任列表 `SignatureKeys`，键优先用 `<publisher>/<keyId>`，
   其次 `<publisher>`：

   ```go
   SignatureKeys: map[string]string{"acme/k1": "<base64 公钥>"}
   ```

3. 签名：

   ```bash
   # 开发目录：直接写入 <dir>/signature.json
   aiext sign <dir> --key keys/acme.pem --publisher acme --key-id k1

   # 使用 .aiext.json / 环境变量
   aiext sign <dir>

   # zip：解包到临时目录 → 签名 → 用同一个打包器重建 zip（原地替换）
   aiext sign dist/hello.zip
   ```

   **zip 字节会变化**：重建会重新排序条目并使用固定时间戳，因此按 zip 字节做
   校验的流程需要重新计算期望值；按包内文件树校验的流程不受影响。

4. 打包时直接签名（源目录保持原样，`signature.json` 只出现在产物里）：

   ```bash
   aiext pack --sign
   ```

   目录里已有旧 `signature.json` 却没有加 `--sign` 时，`pack` 会在 stderr 给出警告。

## 全局选项

```bash
aiext --version
aiext --version --json
aiext pack -h
```

`--version` 读取 `debug.ReadBuildInfo()`：`go install` 安装时显示模块版本，本地
构建显示 `dev`，并附带 Go 版本、OS/arch 与可用的 git commit。

## 测试

```bash
go test ./...
```

测试只使用 `t.TempDir()`，不访问网络。符号链接用例在缺少创建权限的
Windows 环境会自动跳过。
