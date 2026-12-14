#!/usr/bin/env bash
set -u

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
RUNS_ROOT="${MCTOP_RUNS_DIR:-$HOME/mctop-runs/full}"
START_AT="${START_AT:-5000}"
WINDOW="${WINDOW:-10000}"
mkdir -p "$RUNS_ROOT"
exec 9>"$RUNS_ROOT/walker.lock"
if ! flock -n 9; then
	echo "another walker is already running" >&2
	exit 1
fi

start="$START_AT"
while [ "$start" -le 200000 ]; do
	run_date="full-w$(printf '%06d' "$start")"
	out_dir="$RUNS_ROOT/$run_date"
	done_all=0
	if [ -f "$out_dir/summary.txt" ] && [ -f "$out_dir/results.json" ] && [ -f "$out_dir/servers.json" ]; then
		want="$(jq 'length' "$out_dir/servers.json" 2>/dev/null || echo -1)"
		got="$(jq 'length' "$out_dir/results.json" 2>/dev/null || echo -1)"
		if [ "$want" != "-1" ] && [ "$want" = "$got" ]; then
			done_all=1
		fi
	fi
	if [ "$done_all" -eq 1 ]; then
		echo "skip $run_date (already graded)" >&2
	else
		echo "grading window start=$start size=$WINDOW into $out_dir" >&2
		START_INDEX="$start" MAX_SERVERS="$WINDOW" MCTOP_JOBS=12 MCTOP_RUNS_DIR="$RUNS_ROOT" RUN_DATE="$run_date" bash "$SCRIPT_DIR/nightly.sh" >"$RUNS_ROOT/$run_date.log" 2>&1
		code=$?
		if [ "$code" -ne 0 ]; then
			echo "window $run_date failed exit $code" >&2
			exit 1
		fi
		count="$(jq 'length' "$out_dir/servers.json" 2>/dev/null || echo 0)"
		echo "window $run_date servers=$count" >&2
		if [ "$count" -le 2 ]; then
			echo "registry exhausted at start=$start" >&2
			break
		fi
	fi
	start=$((start + WINDOW))
done
