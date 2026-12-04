# aiext

Agent Studio 扩展的开发工具。所有校验都直接复用
[`github.com/aicore-labs/ext`](https://github.com/aicore-labs/ext)
（`install` / `manifest` / `bundle` / `signature`），CLI 只负责参数解析、输出格式与
退出码，因此**开发目录、zip 与宿主三处的校验规则始终一致**。

## 安装

`aiext` 是 Go 单文件可执行程序。可以直接下载 0.1.0 的预编译二进制，也可以用 Go
从源码安装。运行时 `aiext create` 需要 Node.js 20.19+（通过 `npx` 运行 create-vite）。

### 预编译二进制

从 [Releases](https://github.com/aicore-labs/cli/releases) 下载对应平台的
`aiext_0.1.0_<os>_<arch>`（Windows 为 `.exe`），重命名为 `aiext` 后放进 PATH：

```bash
chmod +x aiext_0.1.0_linux_amd64
mv aiext_0.1.0_linux_amd64 ~/.local/bin/aiext
```

macOS 首次运行如被 Gatekeeper 拦截，可执行 `xattr -d com.apple.quarantine aiext`。
每个 Release 附带 `checksums.txt`（SHA-256）。

### go install

要求 Go 1.26+。`aiext` 依赖私有的
[`github.com/aicore-labs/ext`](https://github.com/aicore-labs/ext)，先放行私有模块
（需要能通过 SSH 访问 GitHub）：

```bash
go env -w GOPRIVATE=github.com/aicore-labs/*
go install github.com/aicore-labs/cli@v0.1.0
```

`@latest` 会取最新 tag；仓库没有 tag 时可显式写 `@main`。

`go install` 按模块路径把二进制命名为 `cli`，改名后放进 PATH：

```bash
# macOS / Linux
mv "$(go env GOPATH)/bin/cli" "$(go env GOPATH)/bin/aiext"

# Windows PowerShell
Rename-Item "$(go env GOPATH)\bin\cli.exe" aiext.exe
```

设置了 `GOBIN` 时二进制直接落在 `$(go env GOBIN)`，替换上面的 `GOPATH/bin`。

### 从克隆构建

```bash
git clone git@github.com:aicore-labs/cli.git
cd cli
go build -o aiext .          # Windows: go build -o aiext.exe .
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
```

更新：下载新 Release，或 `git pull && go build -o aiext .`；用 `go install` 时
换用新的版本号重新执行。

## 命令

| 命令 | 作用 | 主要参数 |
|---|---|---|
| `create <dir>` | 交互选择模板，再由 create-vite 选择 UI 框架；依赖指向本地 SDK（默认） | `--id`、`--name`、`--version`、`--sdk-source local\|registry`、`--sdk-root` |
| `run <dir>` | 本地拉起扩展进程：`initialize` → 可选调用 → `$/shutdown` | `--method`、`--params`、`--timeout`、`--command`、`--json` |
| `validate <dir\|zip>` | 校验清单与包内文件布局；失败时逐条打印问题 | `--json` 输出结构化结果 |
| `inspect <zip\|dir>` | 打印 id/name/version/kind/ui.type/runtime/process/agent tools/permissions | `--json` 输出归一化后的 manifest |
| `types <dir\|zip>` | 从清单生成 TS/Go/Python 类型与常量（规则见 `typed-sdk.md` 协议文档） | `--lang ts\|go\|python`、`--out`、`--package`、`--check` |
| `pack <dir> -o <zip>` | 校验后写出确定性 zip，并在写完回读校验 | `-o`、`--ignore <file>`、`--sign --key --publisher [--key-id]` |
| `sign <dir\|zip> --key <pem> --publisher <id>` | 为包写入 `signature.json`；zip 会解包重签名后重建 | `--key-id` |
| `keygen --out <file>` | 生成 Ed25519 PKCS8 PEM 私钥（0600），并打印公钥 base64 | `--out` |

退出码：

| 码 | 含义 |
|---|---|
| `0` | 成功 |
| `1` | 校验失败或业务失败（清单非法、包不合法、密钥不可用等） |
| `2` | 参数或用法错误（缺少参数、未知子命令、未知选项） |

`--json` 模式下 `validate` 只向 stdout 写入一份 JSON，问题清单在 `problems` 字段：

```json
{
  "target": "<dir>",
  "ok": false,
  "problems": ["decode manifest: json: unknown field \"bogus\""]
}
```

## create

`create` 是完全交互的：先选模板，再由 create-vite 选择 UI 框架/变体。

```bash
aiext create <dir> --id com.example.demo [--name "Demo"] [--version 0.1.0] \
  [--sdk-source local|registry] [--sdk-root <sdk root>]
```

模板（`templates/`）：`remote-ui`、`ui-server`、`node`、`python`、`go`。
模板只提供 `manifest.json`、`.extensionignore` 与运行时文件；UI 工程一律由
[`create-vite`](https://github.com/vitejs/vite/tree/main/packages/create-vite)
交互生成（`npx --yes create-vite@7 .`），因此 `create` 必须在真实终端中运行。

- 交互流程：编号选择模板 → create-vite 选择框架/变体 → aiext 写入清单与运行时。
- 固定 `create-vite@7`；需要 Node.js 20.19+ 与 `npx`。非 Vite 模板会被拒绝并清理目录。
- `{{ID}}` / `{{NAME}}` / `{{VERSION}}` 在复制时替换；`--name` 默认取 `--id`。
- 生成后用 `manifest.Parse`（宿主同一套规则）校验清单。
- 目标目录必须不存在或为空；本次创建的目录在失败时会被删除，不留半成品。
- extensionize 补丁：
  - `package.json` 加 `@aicore-labs/ui-sdk`；`node` 另加 `@aicore-labs/node-sdk`、
    `typescript`、`@types/node`；
  - `build` 改为 `vite build --base=./ --outDir=ui --emptyOutDir`
    （保留 create-vite 原有的 `tsc`/`vue-tsc` 前置步骤；`node` 串联
    `build:process` 与 `build:ui`）；
  - 写入 `src/extension.ts`（JS 模板为 `src/extension.js`）包装 `connect()`；
  - 生成扩展专用的 `README.md`；
  - `.extensionignore` 排除 `src/`、`index.html`、`vite.config.*`、
    `tsconfig*.json`、lockfile、`.gitignore` 等源码文件。
- `--sdk-source local`（默认）：
  - 通过 `--sdk-root` 或从工作目录/可执行文件目录向上查找 `sdks`；
  - 所有模板把 `@aicore-labs/ui-sdk` 改成 `file:<abs>/ui-sdk`；`node` 同时改写
    `@aicore-labs/node-sdk`；
  - `go` 模板把 `go.mod` 的 `replace` 改成绝对路径；
  - `python` 模板写入 `process/SDK_LOCAL.md`（`pip install -e <abs>/py-sdk`）。
- `--sdk-source registry` 保留 `^0.1.0`，并提示包尚未发布。

### UI 约定

- `manifest.json` 不随框架变化：`bundled` + `load: server` +
  `entry: ui/index.html`（`remote-ui` 除外）。
- `remote-ui` 保持 `ui.type: remote`：构建产物 `ui/` 由你部署到 `ui.url`
  的 HTTPS origin，zip 里只打 `manifest.json`。
- 顺序：先 `npm install && npm run build`，再 `aiext validate` / `aiext pack`；
  `ui.entry` 必须在打包前存在。
- 开发：`npm run dev` + 在 `manifest.json` 临时加 `ui.devUrl`
  （如 `http://localhost:5173`），打包前移除。
- 宿主 CSP 为 `script-src 'self'`：不能引用 CDN、不能内联脚本、Vue 必须用
  预编译 SFC（runtime compiler 的 `new Function` 会被拦）；外部 API 需写入
  `permissions.network`。
- 需要带类型的 UI 客户端时执行
  `aiext types . --lang ts --out src/extension-types.ts`。

退出码：缺少目录参数、缺少 `--id`、非法 `--sdk-source`、非交互终端为 `2`；
id 非法、目录非空、SDK 缺失、create-vite 失败或产物不是 Vite 工程为 `1`。

## run

```bash
aiext run <dir> [--method echo] [--params '{"value":"hi"}'] \
  [--timeout 10s] [--command "python main.py"] [--json]
```

`run` 不依赖宿主，直接按清单拉起进程：

| `runtime.kind` | 命令 |
|---|---|
| `python` | `python <entry>`，Windows 上先 `python` 再 `py` |
| `node` | `node <entry>` |
| `binary` | `<entry>`，`${os}` / `${arch}` / `${exe}` 按当前平台替换，文件必须存在 |
| `system` | 包内存在的 `entry` 路径，否则当成 PATH 命令名 |
| 任意 | `--command` 覆盖（支持引号，例如 `--command "python main.py"`） |

环境：继承当前环境，再叠加 `process.env`、`AGENT_STUDIO_EXTENSION_ID/ROOT/VERSION/
DATA`（临时数据目录）与 `AGENT_STUDIO_EXTENSION_TOKEN`（随机 hex）。工作目录为
`process.cwd` 或包根。

流程与输出：

1. 发送 `initialize` 通知；
2. 有 `--method` 时发送 `id=1` 请求，逐帧打印（`--json` 缩进）；收到应答即返回，
   应答带 `error`（如未知方法 `-32601`）时退出码 `1`；
3. 发送 `$/shutdown`、关闭 stdin，最多等 5 秒，超时结束整个进程树；
4. `--timeout` 内没有任何应答则退出码 `1`。

> Python SDK 的读取端是 `BufferedReader.read(64 KiB)`，只有读满或 EOF 才返回。
> 因此 500 ms 内没有应答时，`run` 会先发送 `$/shutdown` 并关闭 stdin 来“冲刷”
> 输入；三个 SDK 在 `$/shutdown` 时都会先等正在执行的调用结束，应答仍会到达。
> Node/Go 进程即时应答，不会走到这个分支。

`run` 只使用 `github.com/aicore-labs/ext/install`，不依赖宿主启动逻辑。

## types

```bash
aiext types <dir|zip> --lang ts|go|python [--out <path>] [--package <name>] [--check]
```

按 `typed-sdk.md` 协议（冻结契约，见 core 仓库 `spec/protocol/`）从 `manifest.json` 生成类型与常量；
不执行扩展进程，也不生成任何网络/IO 代码。

| 参数 | 行为 |
|---|---|
| `--lang` | 必填：`ts` → `extension-types.ts`、`go` → `types_gen.go`、`python` → `_types.py` |
| `--out` | 文件路径或已存在的目录（目录会拼接规范文件名）；缺省写 stdout |
| `--package` | 仅 Go：合法的小写 Go 标识符（可含数字/下划线、不能是关键字），缺省 `exttypes` |
| `--check` | 必须配合 `--out`：生成到内存后逐字节比较，**不写盘** |

`--check` 的退出码：

- 与文件一致 → `0`；
- 内容漂移 → `1`，stderr 打印首个差异行号、生成值与磁盘值，以及差异行数；
- 文件不存在 → `1`，并提示去掉 `--check` 重新生成。

生成规则要点：

- 方法与事件按名称排序，对象属性按 key 排序，输出对 git diff 稳定。
- 文件头固定包含 `Code generated by aiext. DO NOT EDIT.`；Go 输出会先经过
  `gofmt`，并保证该标记位于 `package` 之前。
- Schema 缺失或使用 `$ref` / `oneOf` / `anyOf` / `allOf` 时降级为
  `unknown` / `any` / `Any`；字段名不是合法标识符时按契约降级（TS 引号属性、
  Go json tag + 清洗字段名、Python 注释原始 key）。
- 清单非法时退出 `1`，且不会写入半成品文件（先写临时文件再改名）。

退出码：未知/缺失 `--lang`、未知参数、缺少位置参数、`--check` 缺 `--out`、
非法的 `--package` 为 `2`；清单非法、漂移、读取/写入失败为 `1`。

```bash
# 生成到 stdout
aiext types <dir> --lang ts

# 写入规范文件，并在 CI 中校验是否与源码同步
aiext types <dir> --lang ts --out <dir>/ui/extension-types.ts
aiext types <dir> --lang ts --out <dir>/ui/extension-types.ts --check
```

## 打包规则


- 清单必须位于包根目录，或位于**唯一**的顶层目录（与 `install.LoadManifest` 一致）。
  此时以清单所在目录作为打包根，产物里的 `manifest.json` 始终位于 zip 根。
- 打包前先用 `install.InspectDir` 校验；写完后用 `install.Inspect` 回读校验，
  任一步失败都会删除产物，不会留下半个 zip。
- 内置忽略：`.git/`、`node_modules/`、`.DS_Store`、`*.log`、`.extensionignore` 自身。
- 输出 zip 位于包目录内时会被自动排除，避免把上次产物打进包。
- 包内出现任何符号链接或特殊文件都会直接报错，避免把包外内容打进 zip。
- 确定性输出：路径排序、固定时间戳 `1980-01-01T00:00:00Z`、deflate 压缩、
  权限位固定 `0644`。同一目录多次打包字节完全一致。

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

1. 生成密钥（拒绝覆盖已存在的文件）：

   ```bash
   aiext keygen --out keys/acme.pem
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

   # zip：解包到临时目录 → 签名 → 用同一个打包器重建 zip（原地替换）
   aiext sign dist/hello.zip --key keys/acme.pem --publisher acme --key-id k1
   ```

   **zip 字节会变化**：重建会重新排序条目并使用固定时间戳，因此按 zip 字节做
   校验的流程需要重新计算期望值；按包内文件树校验的流程不受影响。

4. 打包时直接签名（源目录保持原样，`signature.json` 只出现在产物里）：

   ```bash
   aiext pack <dir> -o dist/hello.zip \
     --sign --key keys/acme.pem --publisher acme --key-id k1
   ```

   目录里已有旧 `signature.json` 却没有加 `--sign` 时，`pack` 会在 stderr 给出警告。

## 测试

```bash
go test ./...
```

测试只使用 `t.TempDir()`，不访问网络。符号链接用例在缺少创建权限的
Windows 环境会自动跳过。
