#!/usr/bin/env bash
set -euo pipefail

REPO=aloki-alok/mctop
MARK="<!-- mctop-score -->"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

fail() {
	echo "::error::$1"
	exit 1
}

matches() {
	cd "$work" || return 1
	local result=0
	if command -v sha256sum >/dev/null; then
		sha256sum -c wanted.txt >/dev/null 2>&1 || result=1
	else
		shasum -a 256 -c wanted.txt >/dev/null 2>&1 || result=1
	fi
	cd "$OLDPWD" || return 1
	return "$result"
}

lint_server() {
	local pause="mctop-$RANDOM$RANDOM$RANDOM" result=0
	echo "::stop-commands::$pause"
	env -u GH_TOKEN "$MCTOP_BIN" lint "$MCTOP_TARGET" --report json >"$work/lint.json" || result=1
	echo "::$pause::"
	return "$result"
}

install_mctop() {
	local os arch archive base
	case "$(uname -s)" in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	*) fail "mctop runs on Linux and macOS runners" ;;
	esac
	case "$(uname -m)" in
	x86_64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) fail "no mctop release for $(uname -m)" ;;
	esac
	archive="mctop_${os}_${arch}.tar.gz"
	base="https://github.com/$REPO/releases/download/$MCTOP_VERSION"
	if [ "$MCTOP_VERSION" = latest ]; then base="https://github.com/$REPO/releases/latest/download"; fi
	curl -fsSL --retry 3 "$base/$archive" -o "$work/$archive"
	curl -fsSL --retry 3 "$base/checksums.txt" -o "$work/checksums.txt"
	if ! grep " $archive\$" "$work/checksums.txt" >"$work/wanted.txt" || ! matches; then
		fail "the mctop download does not match its checksum"
	fi
	tar -xzf "$work/$archive" -C "$work" mctop || fail "the mctop download did not open"
	MCTOP_BIN="$work/mctop"
}

write_report() {
	jq -r --arg mark "$MARK" --argjson min "$MCTOP_MIN_SCORE" '
		def plain: gsub("[^A-Za-z0-9_./ -]"; "") | .[0:80];
		def rank: {high: 0, medium: 1, low: 2}[.] // 3;
		$mark,
		"### mctop: \(.score)/100",
		"",
		"\(.tool_tokens | length) tools, about \(.tokens) tokens on every agent turn.\(if $min > 0 then " The lowest allowed score is \($min)." else "" end)",
		(if (.findings | length) > 0 then
			"", "| Severity | Finding | Tools |", "| --- | --- | --- |",
			(.findings | group_by(.rule) | sort_by(.[0].severity | rank) | .[] |
				"| \(.[0].severity | plain) | `\(.[0].rule | plain)` | \([.[].tool // empty | "`\(plain)`"] | unique | (.[0:5] | join(", ")) + (if length > 5 then " and more" else "" end)) |")
		else "", "Nothing to fix." end),
		"",
		"Run `mctop lint` on your server to see the fix for each one. [How the score works](https://mctop.org/docs/#lint)."
	' "$work/lint.json" >"$work/report.md"
}

write_comment() {
	[ "${MCTOP_COMMENT:-false}" = true ] || return 0
	if [ -z "${MCTOP_PULL_REQUEST:-}" ]; then
		echo "::notice::mctop writes its comment on pull requests only"
		return 0
	fi
	local comments="repos/$GITHUB_REPOSITORY/issues" old
	old="$(gh api --paginate "$comments/$MCTOP_PULL_REQUEST/comments" --jq ".[] | select(.user.type == \"Bot\" and (.body | startswith(\"$MARK\"))) | .id" | head -n 1)" ||
		{ echo "::warning::mctop could not read the comments on this pull request" && return 0; }
	if [ -n "$old" ]; then
		gh api -X PATCH "$comments/comments/$old" -F body=@"$work/report.md" >/dev/null
	else
		gh api "$comments/$MCTOP_PULL_REQUEST/comments" -F body=@"$work/report.md" >/dev/null
	fi || echo "::warning::mctop could not write the comment. Give the job the pull-requests: write permission."
}

[[ "$MCTOP_MIN_SCORE" =~ ^(100|[1-9]?[0-9])$ ]] || fail "min-score takes 0 to 100"
[ -n "${MCTOP_BIN:-}" ] || install_mctop
if ! lint_server || ! jq -e '.score' "$work/lint.json" >/dev/null; then
	fail "mctop could not read the tool list of this server"
fi
score="$(jq '.score' "$work/lint.json")"
echo "score=$score" >>"$GITHUB_OUTPUT"
write_report
cat "$work/report.md" >>"$GITHUB_STEP_SUMMARY"
write_comment
echo "mctop score: $score/100"
if [ "$score" -lt "$MCTOP_MIN_SCORE" ]; then fail "the score is $score, below the lowest allowed score of $MCTOP_MIN_SCORE"; fi
