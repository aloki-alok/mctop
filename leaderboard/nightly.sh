#!/usr/bin/env bash
set -uo pipefail

MCTOP="${MCTOP:-mctop}"
RUNS_ROOT="${MCTOP_RUNS_DIR:-$HOME/mctop-runs}"
MAX_SERVERS="${MAX_SERVERS:-5000}"
START_INDEX="${START_INDEX:-0}"
PER_SERVER_TIMEOUT="${PER_SERVER_TIMEOUT:-120}"
JOBS="${MCTOP_JOBS:-12}"
case "$JOBS" in
	''|*[!0-9]*) JOBS=12 ;;
esac
if [ "$JOBS" -lt 1 ]; then JOBS=1; fi
REGISTRY_URL="${MCP_REGISTRY_URL:-https://registry.modelcontextprotocol.io/v0/servers}"
RUN_DATE="${RUN_DATE:-$(date +%F)}"
OUT_DIR="$RUNS_ROOT/$RUN_DATE"

mkdir -p "$OUT_DIR"
work_dir="$(mktemp -d)"
trap 'rm -rf "$work_dir"' EXIT
candidates="$work_dir/candidates.tsv"
servers_file="$work_dir/servers.tsv"
results_jsonl="$work_dir/results.jsonl"
: > "$candidates"
: > "$results_jsonl"

cursor=""
while :; do
	curl_args=(-fsSL --retry 3 --retry-delay 5 -G "$REGISTRY_URL" --data-urlencode "limit=100")
	if [ -n "$cursor" ]; then
		curl_args+=(--data-urlencode "cursor=$cursor")
	fi
	if ! page_json="$(curl "${curl_args[@]}")"; then
		echo "registry fetch failed" >&2
		exit 1
	fi
	printf '%s' "$page_json" | jq -r '.servers[].server | select(.remotes and (.remotes | length > 0)) | .name as $n | ([.remotes[] | select(.type == "streamable-http")] + [.remotes[0]]) as $r | select($r[0].url) | [$n, $r[0].url, ($r[0].type // "streamable-http")] | @tsv' >> "$candidates"
	unique_count="$(awk -F '\t' '!seen[$1]++' "$candidates" | wc -l | tr -d ' ')"
	if [ "$unique_count" -ge $((START_INDEX + MAX_SERVERS)) ]; then
		break
	fi
	cursor="$(printf '%s' "$page_json" | jq -r '.metadata.nextCursor // empty')"
	if [ -z "$cursor" ]; then
		break
	fi
done

awk -F '\t' '!seen[$1]++' "$candidates" | tail -n +$((START_INDEX + 1)) | head -n "$MAX_SERVERS" > "$servers_file"
printf 'omnidim-mcp-server\thttps://mcp.omnidim.io/mcp\tstreamable-http\n' >> "$servers_file"
printf 'omnidim-mcp-cloud\thttps://mcp.omnidim.io/mcp\tstreamable-http\n' >> "$servers_file"
jq -R -n '[inputs | split("\t") | {name: .[0], url: .[1], type: .[2]}]' "$servers_file" > "$OUT_DIR/servers.json"

prev_date=""
prev_results=""
for d in "$RUNS_ROOT"/*/; do
	[ -d "$d" ] || continue
	name="$(basename "$d")"
	case "$name" in
		[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]) ;;
		*) continue ;;
	esac
	if [ "$name" \< "$RUN_DATE" ] && [ -f "$d/results.json" ]; then
		if [ -z "$prev_date" ] || [ "$name" \> "$prev_date" ]; then
			prev_date="$name"
			prev_results="$d/results.json"
		fi
	fi
done

grade_one() {
	local index="$1" name="$2" url="$3" remote_type="$4"
	slug="$(printf '%s' "$name" | tr -cs 'A-Za-z0-9._-' '-' | sed 's/^-//; s/-$//')"
	prefix="$(printf '%03d' "$index")"
	server_dir="$OUT_DIR/$prefix-$slug"
	mkdir -p "$server_dir"
	started="$(date +%s)"
	for check in lint clients auth; do
		elapsed=$(( $(date +%s) - started ))
		remaining=$((PER_SERVER_TIMEOUT - elapsed))
		if [ "$remaining" -le 0 ]; then
			jq -n --arg name "$name" --arg url "$url" --arg check "$check" '{name: $name, url: $url, check: $check, status: "timeout", exit: 124, error: "per-server timeout exceeded"}' > "$server_dir/$check.json.tmp"
			mv "$server_dir/$check.json.tmp" "$server_dir/$check.json"
			: > "$server_dir/$check.err"
			continue
		fi
		check_args=("$MCTOP" "$check" "$url" --report json)
		if [ "$check" != "auth" ] && [ "$remote_type" = "sse" ]; then
			check_args+=(--sse)
		fi
		timeout "$remaining" "${check_args[@]}" > "$server_dir/$check.json.tmp" 2> "$server_dir/$check.err.tmp"
		code=$?
		if [ "$code" -ne 124 ] && jq -e . "$server_dir/$check.json.tmp" >/dev/null 2>&1; then
			mv "$server_dir/$check.json.tmp" "$server_dir/$check.json"
			mv "$server_dir/$check.err.tmp" "$server_dir/$check.err"
		else
			status="fail"
			if [ "$code" -eq 124 ]; then
				status="timeout"
			fi
			error_text="$(head -c 1000 "$server_dir/$check.err.tmp")"
			jq -n --arg name "$name" --arg url "$url" --arg check "$check" --arg status "$status" --argjson exit "$code" --arg error "$error_text" '{name: $name, url: $url, check: $check, status: $status, exit: $exit, error: $error}' > "$server_dir/$check.json.tmp"
			mv "$server_dir/$check.json.tmp" "$server_dir/$check.json"
			mv "$server_dir/$check.err.tmp" "$server_dir/$check.err"
		fi
	done
	lint_status="$(jq -r 'if .score != null then "ok" elif .status then .status else "fail" end' "$server_dir/lint.json")"
	lint_score="$(jq -r '.score // empty' "$server_dir/lint.json")"
	clients_status="$(jq -r 'if .clients then "ok" elif .status then .status else "fail" end' "$server_dir/clients.json")"
	clients_works="$(jq -r '[.clients[]? | select(.status == "works")] | length' "$server_dir/clients.json")"
	auth_status="$(jq -r 'if .needs_sign_in != null then "ok" elif .status then .status else "fail" end' "$server_dir/auth.json")"
	auth_needs="$(jq -r '.needs_sign_in // empty' "$server_dir/auth.json")"
	jq -n --arg name "$name" --arg url "$url" --arg type "$remote_type" --arg lint_status "$lint_status" --arg lint_score "$lint_score" --arg clients_status "$clients_status" --argjson clients_works "$clients_works" --arg auth_status "$auth_status" --arg auth_needs "$auth_needs" '{name: $name, url: $url, type: $type, lint_status: $lint_status, lint_score: ($lint_score | if . == "" then null else tonumber end), clients_status: $clients_status, clients_works: $clients_works, auth_status: $auth_status, auth_needs_sign_in: ($auth_needs | if . == "" then null else (. == "true") end)}' >> "$work_dir/results-$prefix.jsonl"
	echo "$name lint=$lint_status score=${lint_score:-} clients=$clients_status auth=$auth_status"
}

index=0
total="$(wc -l < "$servers_file" | tr -d ' ')"
echo "grading $total servers with $JOBS parallel workers into $OUT_DIR" >&2
running=0
while IFS="$(printf '\t')" read -r name url remote_type; do
	[ -n "$name" ] || continue
	index=$((index + 1))
	grade_one "$index" "$name" "$url" "$remote_type" &
	running=$((running + 1))
	if [ "$running" -ge "$JOBS" ]; then
		wait -n
		running=$((running - 1))
	fi
done < "$servers_file"
wait
cat "$work_dir"/results-*.jsonl > "$results_jsonl" 2>/dev/null || true
result_count="$(ls "$work_dir"/results-*.jsonl 2>/dev/null | wc -l | tr -d ' ')"
if [ "$result_count" != "$total" ]; then echo "warning: graded $result_count of $total servers" >&2; fi
jq -s '.' "$results_jsonl" > "$OUT_DIR/results.json.tmp"
mv "$OUT_DIR/results.json.tmp" "$OUT_DIR/results.json"

jq -n --slurpfile results "$OUT_DIR/results.json" --arg date "$RUN_DATE" '{date: $date, total: ($results[0] | length), lint_ok: ([$results[0][] | select(.lint_status == "ok")] | length), lint_fail: ([$results[0][] | select(.lint_status == "fail")] | length), lint_timeout: ([$results[0][] | select(.lint_status == "timeout")] | length), clients_ok: ([$results[0][] | select(.clients_status == "ok")] | length), auth_ok: ([$results[0][] | select(.auth_status == "ok")] | length), average_lint_score: ([$results[0][] | select(.lint_score != null) | .lint_score] | if length == 0 then null else (add / length) end)}' > "$OUT_DIR/summary.json.tmp"
mv "$OUT_DIR/summary.json.tmp" "$OUT_DIR/summary.json"

jq -r '"date: \(.date) total: \(.total) lint_ok: \(.lint_ok) lint_fail: \(.lint_fail) lint_timeout: \(.lint_timeout) clients_ok: \(.clients_ok) auth_ok: \(.auth_ok) average_lint_score: \(.average_lint_score // "none")"' "$OUT_DIR/summary.json" > "$OUT_DIR/summary.txt.tmp"
jq -r '.[] | "\(.name)\tlint=\(.lint_status) score=\(.lint_score // "-") clients=\(.clients_status) auth=\(.auth_status)"' "$OUT_DIR/results.json" >> "$OUT_DIR/summary.txt.tmp"
mv "$OUT_DIR/summary.txt.tmp" "$OUT_DIR/summary.txt"

if [ -n "$prev_results" ]; then
	jq -n --slurpfile prev "$prev_results" --slurpfile curr "$OUT_DIR/results.json" --arg date "$RUN_DATE" --arg prev_date "$prev_date" '{date: $date, previous_date: $prev_date, added: ($curr[0] | map(.name) - $prev[0] | map(.name)), removed: ($prev[0] | map(.name) - $curr[0] | map(.name)), changed: [$curr[0][] as $c | ($prev[0][] | select(.name == $c.name)) as $p | select($p) | select($p.lint_status != $c.lint_status or $p.lint_score != $c.lint_score or $p.clients_status != $c.clients_status or $p.auth_status != $c.auth_status) | {name: $c.name, before: {lint_status: $p.lint_status, lint_score: $p.lint_score, clients_status: $p.clients_status, auth_status: $p.auth_status}, after: {lint_status: $c.lint_status, lint_score: $c.lint_score, clients_status: $c.clients_status, auth_status: $c.auth_status}}]}' > "$OUT_DIR/diff.json.tmp"
else
	jq -n --slurpfile curr "$OUT_DIR/results.json" --arg date "$RUN_DATE" '{date: $date, previous_date: null, added: ($curr[0] | map(.name)), removed: [], changed: []}' > "$OUT_DIR/diff.json.tmp"
fi
mv "$OUT_DIR/diff.json.tmp" "$OUT_DIR/diff.json"

jq -r '"previous: \(.previous_date // "none")", "added: \(.added | length)", "removed: \(.removed | length)", "changed: \(.changed | length)", (.changed[] | "changed: \(.name) lint \(.before.lint_status)/\(.before.lint_score // "-") -> \(.after.lint_status)/\(.after.lint_score // "-") clients \(.before.clients_status) -> \(.after.clients_status) auth \(.before.auth_status) -> \(.after.auth_status)")' "$OUT_DIR/diff.json" > "$OUT_DIR/diff.txt"

cat "$OUT_DIR/summary.txt"
echo "diff: $OUT_DIR/diff.txt"
