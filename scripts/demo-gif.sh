#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

if curl -s -o /dev/null http://localhost:8080/; then
	echo "port 8080 is in use. the demo tape needs it for the demo server." >&2
	exit 1
fi

bin=$(mktemp -d)
go build -o "$bin/mctop" .
go build -o "$bin/demoserver" ./examples/demoserver
"$bin/demoserver" &
server=$!
trap 'kill "$server" 2>/dev/null; rm -rf "$bin"' EXIT

until curl -s -o /dev/null http://localhost:8080/mcp; do
	kill -0 "$server"
	sleep 0.2
done
[ "$(id -u)" = 0 ] && export VHS_NO_SANDBOX=true
PATH="$bin:$PATH" vhs docs/demo.tape
