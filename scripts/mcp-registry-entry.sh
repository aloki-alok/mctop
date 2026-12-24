#!/usr/bin/env bash
set -euo pipefail

version=${1:?usage: mcp-registry-entry.sh <version> <bundle>}
bundle=${2:?usage: mcp-registry-entry.sh <version> <bundle>}
root="$(cd "$(dirname "$0")/.." && pwd)"

test -s "$bundle"
sum="$(openssl dgst -sha256 -r "$bundle")"
jq --arg version "$version" --arg sum "${sum%% *}" \
	'.version = $version | .packages[0].version = $version | .packages[0].fileSha256 = $sum
	| .packages[0].identifier = "https://github.com/aloki-alok/mctop/releases/download/v\($version)/mctop.mcpb"' \
	"$root/packaging/server.json"
