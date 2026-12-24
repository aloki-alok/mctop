#!/usr/bin/env bash
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
failed=0

cat >"$work/mctop" <<'FAKE'
#!/usr/bin/env bash
echo "token=${GH_TOKEN:-none}" >"$FAKE_CALLS.env"
echo "::error::from the server" >&2
[ -z "$FAKE_REPORT" ] && exit 1
printf '%s' "$FAKE_REPORT"
FAKE
cat >"$work/curl" <<'FAKE'
#!/usr/bin/env bash
while [ "$1" != -o ]; do url="$1" && shift; done
case "$url" in
*checksums.txt) printf '%s\n' "$FAKE_CHECKSUMS" >"$2" ;;
*) cp "$FAKE_ARCHIVE" "$2" ;;
esac
FAKE
chmod +x "$work/mctop"
tar -czf "$work/archive.tar.gz" -C "$work" mctop
archive="mctop_$(uname -s | tr '[:upper:]' '[:lower:]')_$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/').tar.gz"
right="$(shasum -a 256 "$work/archive.tar.gz" | cut -d ' ' -f 1)"
wrong="$(printf '%064d' 0)"
cat >"$work/gh" <<'FAKE'
#!/usr/bin/env bash
echo "$*" >>"$FAKE_CALLS"
case "$*" in *--paginate*) printf '%s' "$FAKE_OLD_COMMENT" ;; esac
FAKE
chmod +x "$work/mctop" "$work/gh" "$work/curl"

run() {
	: >"$work/out"
	: >"$work/summary"
	: >"$work/calls"
	env PATH="$work:$PATH" MCTOP_BIN="$work/mctop" MCTOP_TARGET=x MCTOP_VERSION=latest \
		MCTOP_MIN_SCORE=0 GH_TOKEN=secret FAKE_ARCHIVE="$work/archive.tar.gz" GITHUB_REPOSITORY=o/r FAKE_CALLS="$work/calls" FAKE_OLD_COMMENT="" \
		GITHUB_OUTPUT="$work/out" GITHUB_STEP_SUMMARY="$work/summary" "$@" \
		bash "$here/action.sh" >"$work/log" 2>&1
}

expect() {
	if eval "$2"; then echo "PASS $1"; else
		echo "FAIL $1"
		cat "$work/log" "$work/summary" "$work/calls"
		failed=1
	fi
}

good='{"score":88,"tokens":1200,"tool_tokens":{"a":1,"b":2},"findings":[{"rule":"heavy-tool","severity":"medium","tool":"a","message":"m","fix":"f"}]}'
evil='{"score":50,"tokens":1,"tool_tokens":{"a":1},"findings":[{"rule":"heavy-tool","severity":"low","tool":"@everyone](https://evil.example)|<img src=x>`","message":"m","fix":"f"}]}'

run FAKE_REPORT="$good" MCTOP_MIN_SCORE=88 MCTOP_PULL_REQUEST=7
expect "a score at the limit passes" "[ $? -eq 0 ]"
expect "the score is an output" "grep -qx score=88 '$work/out'"
expect "the summary holds the score and the finding" "grep -q '88/100' '$work/summary' && grep -q heavy-tool '$work/summary'"
expect "no comment is written unless asked" "[ ! -s '$work/calls' ]"

run FAKE_REPORT="$good" MCTOP_MIN_SCORE=89
expect "a score below the limit fails" "grep -q 'below the lowest allowed score of 89' '$work/log'"

run FAKE_REPORT=""
expect "a server that does not answer fails" "grep -q 'could not read the tool list' '$work/log'"
expect "the server never sees the token" "grep -qx token=none '$work/calls.env'"
expect "words from the server are not read as workflow commands" "awk '/^::stop-commands::/{off=1} /from the server/{ok=off} END{exit !ok}' '$work/log'"

run FAKE_REPORT="$good" MCTOP_MIN_SCORE=101
expect "a limit over 100 is refused" "grep -q 'min-score takes 0 to 100' '$work/log'"

run FAKE_REPORT="$good" MCTOP_BIN= FAKE_CHECKSUMS="$right  $archive"
expect "a download that matches its checksum runs" "grep -qx score=88 '$work/out'"

run FAKE_REPORT="$good" MCTOP_BIN= FAKE_CHECKSUMS="$wrong  $archive"
expect "a download that does not match never runs" "grep -q 'does not match its checksum' '$work/log' && [ ! -s '$work/out' ]"

run FAKE_REPORT="$good" MCTOP_BIN= FAKE_CHECKSUMS="$right  another.tar.gz"
expect "a download with no checksum never runs" "grep -q 'does not match its checksum' '$work/log' && [ ! -s '$work/out' ]"

same='{"score":70,"tokens":1,"tool_tokens":{"a":1},"findings":[{"rule":"r","severity":"low","tool":"a"},{"rule":"r","severity":"low","tool":"a"},{"rule":"r","severity":"low","tool":"a"},{"rule":"r","severity":"low","tool":"a"},{"rule":"r","severity":"low","tool":"a"},{"rule":"r","severity":"low","tool":"a"}]}'
run FAKE_REPORT="$same"
expect "one tool with many findings is listed once" "grep -qF '| \`a\` |' '$work/summary'"

run FAKE_REPORT="$evil"
expect "a tool name cannot add a mention, a link or HTML" "! grep -qE '@everyone|\]\(https://evil|<img' '$work/summary'"

run FAKE_REPORT="$good" MCTOP_COMMENT=true MCTOP_PULL_REQUEST=7
expect "the first run adds a comment" "grep -q 'issues/7/comments -F' '$work/calls'"

run FAKE_REPORT="$good" MCTOP_COMMENT=true MCTOP_PULL_REQUEST=7 FAKE_OLD_COMMENT=99
expect "the next run changes the same comment" "grep -q 'PATCH repos/o/r/issues/comments/99' '$work/calls'"

exit "$failed"
