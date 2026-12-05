# Extension templates

`aiext create <dir>` is interactive by default: it first asks which template to
use (these embedded trees, `embed`ed by `templates.go`), then runs
[`create-vite`](https://github.com/vitejs/vite/tree/main/packages/create-vite)
so you pick the UI framework and variant. Pass `--template <name>` and
`--ui <create-vite-template>` to run fully non-interactively. Templates only
carry the manifest, ignore rules and runtime files; UI source always comes from
create-vite.

## Matrix

| Template | UI | Runtime | UI build | Runtime build |
|---|---|---|---|---|
| `remote-ui` | `remote` — deployed to your HTTPS origin | – | `npm run build` → deploy `ui/` | – |
| `ui-server` | `bundled` + `load=server` | – | `npm run build` → `ui/` | – |
| `node` | `bundled` + `load=server` | Node (`>=20`) | `npm run build:ui` | `build:process` (`tsc`) |
| `python` | `bundled` + `load=server` | Python (`>=3.10`) | `npm run build` | Python entry direct |
| `go` | `bundled` + `load=server` | Go binary (`platforms`) | `aiext pack` | `aiext dev` / `aiext pack` (`go build`) |

All five are `kind: "ui"` and declare `permissions.notifications: true` for the
generated page sample. `node`, `python` and `go` also declare
`permissions.agentTools: true`, `permissions.storage: "host"`, one `hello`
`agent.tools` entry backed by a `process` handler, and a `GREETING` setting
exported as `EXT_GREETING`.

## Placeholders

| Placeholder | Source | Notes |
|---|---|---|
| `{{ID}}` | `--id` | must match `^[a-z0-9][a-z0-9._-]{2,63}$` (host manifest rule) |
| `{{NAME}}` | `--name` (default: the id) | display name |
| `{{VERSION}}` | `--version` (default `0.1.0`) | SemVer |

Substitution is plain text replacement over every file in the template. After
copying, `create` runs the generated `manifest.json` through
`manifest.Parse` — the same code the host uses — and fails instead of writing an
invalid package.

All templates use the three placeholders in `manifest.json`.

## Interaction

- Interactive mode requires a real terminal: it prompts for the template, then
  hands the terminal to create-vite for the framework/variant prompt.
- Non-interactive mode requires both `--template` and `--ui`; create-vite runs
  with `--no-interactive --template` so it never prompts, and
  `package.json.name` is rewritten for the target.
- `create-vite@latest` is used; `npx` and a Node.js version satisfying its
  `engines` are required. A preflight verifies `--no-interactive` and
  `--no-immediate` are still documented. If a new create-vite major changes the
  layout, extensionize fails on a non-Vite build or leaves the stock page in
  place instead of writing a broken package.
- Scaffolding always runs in `<dir>/aiext-scaffold` and is moved into the target
  after success. create-vite never installs or starts a dev server during this
  phase (`--no-immediate`); aiext offers `npm install` or install + `aiext dev`
  after patching, and accepts `--install` / `--start`.
- Extra create-vite boolean flags can be forwarded with repeated `--ui-arg`,
  for example `--ui-arg=--eslint --ui-arg=--devtools`. Flags aiext manages
  (`--template`, `--immediate`, `--interactive`, `--overwrite`) are rejected.
- After scaffolding, aiext patches the Vite project into a packable extension:
  `@aicore-labs/ui-sdk` dependency, `base: './'` + `outDir: ui` build flags,
  `src/extension.ts|js` wrapper, `.extensionignore` entries and a generated
  README.
- Templates ship no `.sh` or `.ps1` files: `aiext dev` builds the process,
  `aiext pack` builds the process and UI, and `--build` / `--no-build` cover
  custom or prebuilt projects.
- For React and Vue (detected from `package.json` dependencies), the
  create-vite page is replaced by a working sample: connect status, host theme,
  host storage counter, `notify` and `window.popout` / `dock`. Svelte, Solid,
  Preact, Lit and vanilla keep the create-vite page.
- Non-Vite templates are rejected and the half-created directory is removed.

## SDK source

### `--sdk auto` (default)

Python projects use the GitHub Release wheel. Other templates search upward for
a `sdks/` checkout containing the SDK packages; if found, dependencies point at
the local checkout, otherwise they keep the published versions.
`--sdk-root <path>` (or `sdk.root` in `.aiext.json`) pins a local checkout.

### `--sdk github`

Python-only, and the default for python. Writes the `aicore-py-sdk` GitHub
Release wheel into `requirements.txt` and generates `process/SDK_GITHUB.md`, so
the project can be installed before the package is published on PyPI.

### `--sdk registry`

Leaves dependency versions as published: `@aicore-labs/ui-sdk@^0.1.0` and
`github.com/aicore-labs/go-sdk v0.1.0`. `@aicore-labs/node-sdk` and `aicore-py-sdk` are
not on a registry yet, so `create` warns for the `node` and `python` templates.

### `--sdk local`

Use the checkout you are working in:

- finds `sdks` by walking up from the current directory, then from the
  executable directory; `--sdk-root <sdk root>` skips detection;
- **every template**: rewrites `@aicore-labs/ui-sdk` in `package.json` to
  `file:<abs>/sdks/ui-sdk`; `node` also rewrites `@aicore-labs/node-sdk`;
- **Go**: adds `replace github.com/aicore-labs/go-sdk => <abs>/sdks/go-sdk` to
  `go.mod`;
- **Python**: writes `process/SDK_LOCAL.md` with
  `pip install -e <abs>/sdks/py-sdk` (a checkout named `py_sdk` is accepted too)
  and records the resolved source in `.aiext.json`; `aiext create --install` /
  `aiext dev` create `.venv` and install the SDK plus `requirements.txt`.
  The package imports as `aicore_py_sdk` (PyPI name `aicore-py-sdk`).

## After creating

| Template | Next steps |
|---|---|
| `remote-ui` | `npm install && npm run build`, deploy `ui/` to the origin in `ui.url`, keep `ui.allowedOrigins` in sync |
| `ui-server` | `aiext dev .`, then `aiext pack .` |
| `node` | `aiext dev .`, then `aiext pack .` |
| `python` | `aiext dev .` (creates `.venv` and installs dependencies), then `aiext pack .` |
| `go` | `aiext dev .`, then `aiext pack .` |

For bundled templates, `aiext dev` installs UI dependencies when needed, builds
the process, starts Vite and manages `ui.devUrl`; `aiext pack` builds the process
and UI before packing. `npm run build` is only needed when you want the UI output
without packaging.

Then, for every template:

```bash
aiext pack <dir>              # builds bundled UI/process, writes <dir>/dist/<id>-<version>.zip
aiext check <dir>             # after the build, if you want the package summary
```

`create` prints the same list tailored to the chosen template.

## Adding a template

1. Add `files/<name>/` with at least `manifest.json` and `.extensionignore`;
   runtime source files live here too. UI source is never part of a template —
   create-vite provides it.
2. Keep it tiny and readable — no frameworks, no committed `node_modules`, no
   build output, and no `.sh` / `.ps1` build scripts.
3. `go test ./templates/...` parses every manifest and fails on a broken
   template; `go test ./...` creates each template end to end.

Page samples live in `samples/<framework>-<language>/` (embedded by
`samples.go`), deliberately outside `files/` so `Names()` only lists extension
templates.

A file whose name ends in `.tmpl` is written without that suffix, which is how
`go` ships `go.mod.tmpl` and `process/main.go.tmpl`: a directory holding
a real `go.mod` is its own Go module, so `go:embed` would skip the whole tree,
while a real `.go` file elsewhere in the module would be picked up by the repo's
`go build ./...`. The generated project gets plain `go.mod` and `process/main.go`.
