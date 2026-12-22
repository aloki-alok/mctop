#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

mkdir -p web/out
GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o web/out/engine.wasm ./web
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" web/out/wasm_exec.js
chmod 644 web/out/wasm_exec.js
