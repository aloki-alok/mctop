#!/usr/bin/env bash
set -euo pipefail

version=${1:?usage: build-mcpb.sh <version> <out-dir>}
out=${2:?usage: build-mcpb.sh <version> <out-dir>}
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$out" "$work/bundle/server" "$work/parts"
out="$(cd "$out" && pwd)"

build() {
	(cd "$root" && CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$3" .)
}

build darwin amd64 "$work/parts/amd64" &
build darwin arm64 "$work/parts/arm64" &
build linux amd64 "$work/bundle/server/mctop-linux-x86_64" &
build linux arm64 "$work/bundle/server/mctop-linux-aarch64" &
build windows amd64 "$work/bundle/server/mctop.exe" &
for job in $(jobs -p); do wait "$job"; done
(cd "$root" && go run github.com/randall77/makefat@v0.0.0-20210315173500-7ddd0e42c844 "$work/bundle/server/mctop-darwin" "$work/parts/amd64" "$work/parts/arm64")
cp "$root/packaging/mctop-linux" "$work/bundle/server/"
chmod +x "$work/bundle/server/"*

jq --arg version "$version" '.version = $version' "$root/packaging/manifest.json" >"$work/bundle/manifest.json"
cp "$root/LICENSE" "$work/bundle/"
rm -f "$out/mctop.mcpb"
(cd "$work/bundle" && zip -qr -X "$out/mctop.mcpb" .)
