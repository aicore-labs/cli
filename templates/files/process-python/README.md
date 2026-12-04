# {{NAME}} (Python process + static UI)

```
manifest.json        UI + runtime + process + agent tool declarations
process/main.py      bridge handlers (echo, hello)
requirements.txt     no third-party runtime dependencies
ui/index.html        static UI, no bundler
ui/main.js           connect() + ext.call('echo', …)
ui/vendor/           SDK build copied by `create --sdk-source local`
```

## Install the SDK

```bash
pip install -e <repo>/sdks/py-sdk   # local checkout (written to process/SDK_LOCAL.md)
pip install py-sdk                 # published package
```

Without installing, add `<repo>/sdks/py-sdk` to `PYTHONPATH` so `import py_sdk`
resolves. Python 3.10+ is required.

## Run the bridge without the host

```bash
agentstudio-ext run . --method echo --params "{\"value\":\"hi\"}"
agentstudio-ext run . --method hello --params "{}" --json
```

`run` spawns `python process/main.py` with the `AGENT_STUDIO_EXTENSION_*`
environment, sends `initialize`, performs the call and then `$/shutdown`.

## Handlers

- `echo(ctx, params)` returns its params unchanged.
- `hello(ctx, params)` emits `$/progress` and renders `EXT_GREETING` (the
  `GREETING` setting) into the message.

Handlers are registered with `@serve.handler("name")`; each name must also be
listed in `process.bridge.methods` or the host answers `-32601`. Reserved names
(`initialize`, `$/…`, `service.ready`, `host/…`) are rejected at registration.

## stdout is protocol-only

`serve.run()` moves the real stdout to the protocol stream and points fd 1 at
stderr, so `print()` is safe. Never write to the protocol stream by hand.

## Validate and pack

```bash
agentstudio-ext validate .
agentstudio-ext pack . -o dist/{{ID}}-{{VERSION}}.zip
```
