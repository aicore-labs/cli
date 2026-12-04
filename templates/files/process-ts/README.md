# {{NAME}} (Node.js process + static UI)

```
manifest.json          UI + runtime + process + agent tool declarations
process/main.ts        bridge handlers (echo, hello), compiled to process/dist/main.js
process/tsconfig.json  tsc config for the process build
ui/index.html          static UI, no bundler
ui/main.js             connect() + ext.call('echo', …)
ui/vendor/             SDK build copied by `create --sdk-source local`
```

## Build the process

```bash
npm install
npm run build        # tsc -p process/tsconfig.json -> process/dist/main.js
```

The UI has **no build step**: `ui/main.js` imports
`./vendor/extension-ui.js`, which `agentstudio-ext create` copies from
`sdks/ui-sdk/dist/index.js`. With `--sdk-source registry` nothing is
copied; build the UI SDK yourself (`npm run build` in `sdks/ui-sdk`) and
drop `dist/index.js` into `ui/vendor/extension-ui.js`.

## Run the bridge without the host

```bash
agentstudio-ext run . --method echo --params "{\"value\":\"hi\"}"
agentstudio-ext run . --method hello --params "{}" --json
```

`run` spawns the process with the `AGENT_STUDIO_EXTENSION_*` environment, sends
`initialize`, performs the requested call, prints every frame on stdout and then
sends `$/shutdown`.

## Handlers

- `echo` returns its params unchanged — handy for wiring up the UI.
- `hello` emits `$/progress` and renders `EXT_GREETING` (the `GREETING`
  setting) into the message. It backs the manifest `agent.tools` entry, so the
  Agent can call it; UI calls arrive through `process.bridge.methods`.

Every new method must be declared in `process.bridge.methods` or the host
answers `-32601` without spawning anything.

## stdout is protocol-only

The SDK redirects `console.log/info/debug` to stderr. Never write to
`process.stdout` yourself.

## Validate and pack

```bash
npm run build
agentstudio-ext validate .
agentstudio-ext pack . -o dist/{{ID}}-{{VERSION}}.zip
```
