# {{NAME}} (bundled UI, Vite + TypeScript)

Source lives in `src/`; `vite build` writes the shipped package tree to `ui/`
(`ui.entry` is `ui/index.html`).

## Build

```bash
npm install
npm run build        # -> ui/index.html + ui/assets/*
```

`vite.config.ts` sets `base: './'` so assets resolve from the `app://` origin
the host serves the package from, and `outDir: '../ui'` +
`emptyOutDir: true` so stale assets never ship.

## Develop against the host

```bash
npm run dev          # http://localhost:5173
```

Add `ui.devUrl: "http://localhost:5173"` to `manifest.json` and install the
folder as an unpacked extension; the host loads the dev server instead of
`ui/index.html`. Remove `ui.devUrl` before packing.

## What the example does

- `connect()` performs the `ext/hello` → `host/init` handshake and resolves
  with the client (`context`, `theme`, `storage`, `settings`, `window`, …).
- `ext.settings.get()` renders the manifest `settings` values (secrets are
  never sent to the UI).
- `ext.storage.get/set` needs `permissions.storage: "host"`.
- `ext.defineTool('page.summarise', …)` answers `ui/tool.call`; the tool result
  is what the Agent sees, so return data instead of throwing for business
  failures.

## Validate and pack

```bash
npm run build
agentstudio-ext validate .
agentstudio-ext pack . -o dist/{{ID}}-{{VERSION}}.zip
```
