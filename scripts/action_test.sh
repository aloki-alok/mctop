#!/usr/bin/env bash
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
failed=0

cat >"$work/mctop" <<'FAKE'
#!/usr/bin/env bash
[ -z "$FAKE_REPORT" ] && exit 1
printf '%s' "$FAKE_REPORT"
FAKE
cat >"$work/gh" <<'FAKE'
#!/usr/bin/env bash
echo "$*" >>"$FAKE_CALLS"
case "$*" in *--paginate*) printf '%s' "$FAKE_OLD_COMMENT" ;; esac
FAKE
chmod +x "$work/mctop" "$work/gh"

run() {
	: >"$work/out"
	: >"$work/summary"
	: >"$work/calls"
	env PATH="$work:$PATH" MCTOP_BIN="$work/mctop" MCTOP_TARGET=x MCTOP_VERSION=latest \
		MCTOP_MIN_SCORE=0 GITHUB_REPOSITORY=o/r FAKE_CALLS="$work/calls" FAKE_OLD_COMMENT="" \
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

run FAKE_REPORT="$good" MCTOP_MIN_SCORE=88
expect "a score at the limit passes" "[ $? -eq 0 ]"
expect "the score is an output" "grep -qx score=88 '$work/out'"
expect "the summary holds the score and the finding" "grep -q '88/100' '$work/summary' && grep -q heavy-tool '$work/summary'"
expect "no comment is written unless asked" "[ ! -s '$work/calls' ]"

run FAKE_REPORT="$good" MCTOP_MIN_SCORE=89
expect "a score below the limit fails" "[ $? -ne 0 ]"

run FAKE_REPORT=""
expect "a server that does not answer fails" "[ $? -ne 0 ]"

run FAKE_REPORT="$evil"
expect "a tool name cannot add a mention, a link or HTML" "! grep -qE '@everyone|\]\(https://evil|<img' '$work/summary'"

run FAKE_REPORT="$good" MCTOP_COMMENT=true MCTOP_PULL_REQUEST=7
expect "the first run adds a comment" "grep -q 'issues/7/comments -F' '$work/calls'"

run FAKE_REPORT="$good" MCTOP_COMMENT=true MCTOP_PULL_REQUEST=7 FAKE_OLD_COMMENT=99
expect "the next run changes the same comment" "grep -q 'PATCH repos/o/r/issues/comments/99' '$work/calls'"

exit "$failed"
