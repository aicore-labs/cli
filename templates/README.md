# Extension templates

`agentstudio-ext create <template> <dir> --id <id>` scaffolds a working extension
from these embedded trees (`embed`ed by `templates.go`, so the CLI needs no
external files).

## Matrix

| Template | UI | Process | Build step | Needs a runtime |
|---|---|---|---|---|
| `remote-ui` | `remote` — served by your origin | – | your own bundler | – |
| `ui-server` | `bundled` + `load=server` (Vite → `ui/`) | – | `npm run build` | Node (build only) |
| `process-ts` | `bundled` + static `ui/` | Node (`>=20`) | `npm run build` | Node 20+ |
| `process-python` | `bundled` + static `ui/` | Python (`>=3.10`) | none | Python 3.10+ |
| `process-go` | `bundled` + static `ui/` | Go binary (`platforms`) | `build.ps1` / `build.sh` | Go 1.22+ (build only) |

All five are `kind: "ui"`. The three process templates declare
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

Only the placeholders a template actually needs are present: `remote-ui` and
`ui-server` use all three, the process templates use `{{ID}}`, `{{NAME}}` and
`{{VERSION}}` for the manifest, README title and package metadata.

## SDK source

### `--sdk-source local` (default)

Use the checkout you are working in:

- finds `sdks` by walking up from the current directory, then from the
  executable directory; `--sdk-root <sdk root>` skips detection;
- **TypeScript**: rewrites `@aicore-labs/ui-sdk` and/or
  `@aicore-labs/node-sdk` in `package.json` to
  `file:<abs>/sdks/ui-sdk` / `.../sdks/node-sdk`;
- **Go**: rewrites the `replace github.com/aicore-labs/go-sdk` line in
  `go.mod` to the absolute `sdks/go-sdk`;
- **Python**: writes `process/SDK_LOCAL.md` with
  `pip install -e <abs>/sdks/py-sdk` (a checkout named `py_sdk` is accepted too);
- **static UI templates** (`process-ts`, `process-python`, `process-go`): copies
  every `.js` from `sdks/ui-sdk/dist/` to `ui/vendor/` (multi-file ESM,
  entry `vendor/index.js`). Build the UI SDK first (`npm install && npm run
  build` in `sdks/ui-sdk`); a missing build fails the command with that hint.

### `--sdk-source registry`

Leaves dependency names as published (`^0.1.0`) and copies no vendor file.
Nothing is on a registry yet, so `create` prints a warning and the install
commands below will fail until the packages are published.

## After creating

| Template | Next steps |
|---|---|
| `remote-ui` | point `ui.url` / `ui.allowedOrigins` at your origin, bundle the UI with `@aicore-labs/ui-sdk`, deploy |
| `ui-server` | `npm install && npm run build`, then `agentstudio-ext validate .` |
| `process-ts` | `npm install && npm run build`, `agentstudio-ext run . --method echo` |
| `process-python` | `pip install -e …/sdks/py-sdk`, `agentstudio-ext run . --method echo` |
| `process-go` | `./build.ps1` or `./build.sh`, `agentstudio-ext run . --method echo` |

Then, for every template:

```bash
agentstudio-ext validate <dir>
agentstudio-ext pack <dir> -o dist/<id>-<version>.zip
```

`create` prints the same list tailored to the chosen template.

## Adding a template

1. Add `files/<name>/` with at least `manifest.json`, `.extensionignore` and
   `README.md`.
2. Keep it tiny and readable — no frameworks, no React, no committed
   `node_modules` or build output.
3. `go test ./cli/templates/...` parses every manifest and fails on a broken
   template; `go test ./cli/...` creates each template end to end.

A file whose name ends in `.tmpl` is written without that suffix, which is how
`process-go` ships `go.mod.tmpl` and `process/main.go.tmpl`: a directory holding
a real `go.mod` is its own Go module, so `go:embed` would skip the whole tree,
while a real `.go` file elsewhere in the module would be picked up by the repo's
`go build ./...`. The generated project gets plain `go.mod` and `process/main.go`.
