#!/usr/bin/env bash
# Build the extension process for the current platform into bin/<os>/<arch>/<exe>.
set -euo pipefail

cd "$(dirname "$0")"

goos="$(go env GOOS)"
goarch="$(go env GOARCH)"
exe="extension"
if [ "$goos" = "windows" ]; then
  exe="extension.exe"
fi

out="bin/$goos/$goarch/$exe"
mkdir -p "$(dirname "$out")"
go build -trimpath -o "$out" ./process
echo "built $out"
