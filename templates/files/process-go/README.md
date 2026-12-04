# {{NAME}} (Go process + static UI)

```
manifest.json   UI + binary runtime + platforms + process + agent tool declarations
process/main.go bridge handlers (echo, hello) built with github.com/aicore-labs/go-sdk
build.ps1       build for the current platform (Windows)
build.sh        build for the current platform (macOS / Linux)
ui/             static UI, no bundler
bin/<os>/<arch>/extension[.exe]   built binaries; process.entry is bin/${os}/${arch}/extension${exe}
```

## Build

```bash
./build.ps1            # Windows PowerShell
./build.sh             # macOS / Linux
```

If the execution policy blocks the script, run
`powershell -NoProfile -ExecutionPolicy Bypass -File .\build.ps1`.

Both scripts write `bin/<goos>/<goarch>/extension[.exe]`, which is exactly what
`process.entry: "bin/${os}/${arch}/extension${exe}"` resolves to (`${exe}` is
the suffix: `.exe` on Windows, empty elsewhere). The host picks the
binary for its own platform, so every supported platform needs a file.

`go.mod` replaces `github.com/aicore-labs/go-sdk` with a local path.
`agentstudio-ext create --sdk-source local` rewrites it to the absolute SDK
directory; edit the `replace` line if you move the checkout. With
`--sdk-source registry` it stays as `../../sdks/go-sdk`, which only works when the
project lives next to the SDK.

## Cross-compile

`platforms` lists `windows/amd64`, `darwin/arm64` and `linux/amd64`. Build each
of them before packing:

```bash
GOOS=windows GOARCH=amd64 go build -trimpath -o bin/windows/amd64/extension.exe ./process
GOOS=darwin  GOARCH=arm64 go build -trimpath -o bin/darwin/arm64/extension     ./process
GOOS=linux   GOARCH=amd64 go build -trimpath -o bin/linux/amd64/extension      ./process
```

```powershell
$env:GOOS = 'windows'; $env:GOARCH = 'amd64'; go build -trimpath -o bin/windows/amd64/extension.exe ./process
$env:GOOS = 'darwin';  $env:GOARCH = 'arm64'; go build -trimpath -o bin/darwin/arm64/extension ./process
$env:GOOS = 'linux';   $env:GOARCH = 'amd64'; go build -trimpath -o bin/linux/amd64/extension ./process
Remove-Item Env:GOOS, Env:GOARCH
```

## Run the bridge without the host

```bash
agentstudio-ext run . --method echo --params "{\"value\":\"hi\"}"
```

`run` substitutes `${os}`/`${arch}` and the `${exe}` suffix for the current
platform, requires the binary to exist, then sends `initialize`, the call and
`$/shutdown`.

## Handlers

- `echo` decodes the params and returns them unchanged (invalid JSON answers
  `-32602`).
- `hello` emits `$/progress` and renders `EXT_GREETING` (the `GREETING`
  setting).

`stdout` carries protocol frames only; `log` is pointed at stderr.

## Validate and pack

```bash
./build.ps1
agentstudio-ext validate .
agentstudio-ext pack . -o dist/{{ID}}-{{VERSION}}.zip
```

`.extensionignore` keeps `process/`, `go.mod`, `go.sum`, `build.*`, `README.md`
and `.gitignore` out of the zip, so only `manifest.json`, `ui/` and `bin/` ship.
