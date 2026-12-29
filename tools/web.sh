#!/bin/bash
# Builds the browser version into bin/web. Then run:
#   go run ./cmd/tzod-server -web bin/web
set -euo pipefail
cd "$(dirname "$0")/.."
out=bin/web
mkdir -p "$out"
GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o "$out/tzod.wasm" ./cmd/tzod
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" web/index.html "$out/"
rm -f "$out/data.zip"
(cd data && zip -q -r -X "../$out/data.zip" . -x '*.DS_Store')
ls -lh "$out"
