# {{NAME}} (remote UI)

The host loads `ui.url` in an iframe. Nothing is bundled into the package:
change `ui.url` and `ui.allowedOrigins` to your own origin before packing.

## 1. Add the UI SDK

The SDK is a plain ESM package with no runtime dependencies. Use a bundler
(Vite, esbuild, webpack, Rollup) so the import resolves at build time:

```bash
npm install @aicore-labs/ui-sdk
```

```ts
// src/main.ts
import { connect } from '@aicore-labs/ui-sdk'

async function main(): Promise<void> {
  const ext = await connect()
  console.log(ext.context.extension.id, ext.context.window.instanceId)
  await ext.storage.set('lastOpenedAt', new Date().toISOString())

  ext.defineTool('page.summarise', async (args) => ({ ok: true, received: args }))
  ext.onTheme((theme) => document.documentElement.setAttribute('data-theme', theme))
  window.addEventListener('pagehide', () => ext.dispose())
}

void main()
```

`connect()` performs the whole handshake: it posts
`{"jsonrpc":"2.0","method":"ext/hello","params":{"protocol":1,"nonce":"…"}}` to
`window.parent`, keeps a nonce-matched listener open, and resolves only after
`host/init`. **A remote page that does not post `ext/hello` never receives
`host/init`** — the host keeps waiting and then discards the instance. Do not
hand-roll the handshake.

## 2. Handshake requirements

- The page must be loaded in an iframe created by the host (embedded or popout);
  `connect()` rejects with `NO_PARENT` otherwise.
- The origin the host assigns to the instance must be listed in
  `ui.allowedOrigins`, otherwise `host/init` is never sent.
- Serve the page from an HTTPS origin and keep it reachable; the host does not
  proxy remote UIs.
- If `host/init` carries no `MessagePort`, the SDK keeps using
  `window.parent.postMessage`; nothing to do on your side.

## 3. Development

```bash
npm install
npm run dev          # your own dev server, e.g. Vite on http://localhost:5173
```

Point `ui.url` at the dev server while iterating (the host validates
`ui.allowedOrigins`, so add `http://localhost:5173` there too). `src/main.ts` in
this template is the reference snippet above; copy it into your project.

## 4. Validate and pack

```bash
agentstudio-ext validate .
agentstudio-ext pack . -o dist/{{ID}}-{{VERSION}}.zip
```
