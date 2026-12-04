# Extension templates

`aiext create <dir> --id <id>` is fully interactive: it first asks which
template to use (these embedded trees, `embed`ed by `templates.go`), then runs
[`create-vite`](https://github.com/vitejs/vite/tree/main/packages/create-vite)
so you pick the UI framework and variant. Templates only carry the manifest,
ignore rules and runtime files; UI source always comes from create-vite.

## Matrix

| Template | UI | Runtime | UI build | Runtime build |
|---|---|---|---|---|
| `remote-ui` | `remote` — deployed to your HTTPS origin | – | `npm run build` → deploy `ui/` | – |
| `ui-server` | `bundled` + `load=server` | – | `npm run build` → `ui/` | – |
| `node` | `bundled` + `load=server` | Node (`>=20`) | `npm run build:ui` | `build:process` (`tsc`) |
| `python` | `bundled` + `load=server` | Python (`>=3.10`) | `npm run build` | Python entry direct |
| `go` | `bundled` + `load=server` | Go binary (`platforms`) | `npm run build` | `build.ps1` / `build.sh` |

All five are `kind: "ui"`. `node`, `python` and `go` declare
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

- `create` requires a real terminal: it prompts for the template, then hands
  the terminal to create-vite for the framework/variant prompt.
- `create-vite@7` is pinned; Node.js 20.19+ and `npx` are required.
- After scaffolding, aiext patches the Vite project into a packable extension:
  `@aicore-labs/ui-sdk` dependency, `base: './'` + `outDir: ui` build flags,
  `src/extension.ts|js` wrapper, `.extensionignore` entries and a generated
  README.
- Non-Vite templates are rejected and the half-created directory is removed.

## SDK source

### `--sdk-source registry` (default)

Leaves dependency versions as published: `@aicore-labs/ui-sdk@^0.1.0` and
`github.com/aicore-labs/go-sdk v0.1.0`. `@aicore-labs/node-sdk` and `py-sdk` are
not on a registry yet, so `create` warns for the `node` and `python` templates.

### `--sdk-source local`

Use the checkout you are working in:

- finds `sdks` by walking up from the current directory, then from the
  executable directory; `--sdk-root <sdk root>` skips detection;
- **every template**: rewrites `@aicore-labs/ui-sdk` in `package.json` to
  `file:<abs>/sdks/ui-sdk`; `node` also rewrites `@aicore-labs/node-sdk`;
- **Go**: adds `replace github.com/aicore-labs/go-sdk => <abs>/sdks/go-sdk` to
  `go.mod`;
- **Python**: writes `process/SDK_LOCAL.md` with
  `pip install -e <abs>/sdks/py-sdk` (a checkout named `py_sdk` is accepted too).

## After creating

| Template | Next steps |
|---|---|
| `remote-ui` | `npm install && npm run build`, deploy `ui/` to the origin in `ui.url`, keep `ui.allowedOrigins` in sync |
| `ui-server` | `npm install && npm run build`, then `aiext validate .` |
| `node` | `npm install && npm run build`, `aiext run . --method echo` |
| `python` | `pip install -e …/sdks/py-sdk`, `npm install && npm run build`, `aiext run . --method echo` |
| `go` | `npm install && npm run build`, `./build.ps1` or `./build.sh`, `aiext run . --method echo` |

For every bundled template, build the Vite app (`npm run build`) before
`aiext validate` / `aiext pack`; generated next steps already include it.

Then, for every template:

```bash
aiext validate <dir>
aiext pack <dir> -o dist/<id>-<version>.zip
```

`create` prints the same list tailored to the chosen template.

## Adding a template

1. Add `files/<name>/` with at least `manifest.json` and `.extensionignore`;
   runtime files (process entry, build scripts) live here too. UI source is
   never part of a template — create-vite provides it.
2. Keep it tiny and readable — no frameworks, no committed `node_modules` or
   build output.
3. `go test ./cli/templates/...` parses every manifest and fails on a broken
   template; `go test ./cli/...` creates each template end to end.

A file whose name ends in `.tmpl` is written without that suffix, which is how
`go` ships `go.mod.tmpl` and `process/main.go.tmpl`: a directory holding
a real `go.mod` is its own Go module, so `go:embed` would skip the whole tree,
while a real `.go` file elsewhere in the module would be picked up by the repo's
`go build ./...`. The generated project gets plain `go.mod` and `process/main.go`.
