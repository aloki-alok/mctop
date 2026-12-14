#!/usr/bin/env bash
set -u

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
RUNS_ROOT="${MCTOP_RUNS_DIR:-$HOME/mctop-runs/full}"
START_AT="${START_AT:-5000}"
WINDOW="${WINDOW:-10000}"
mkdir -p "$RUNS_ROOT"

start="$START_AT"
while [ "$start" -le 200000 ]; do
	run_date="full-w$(printf '%06d' "$start")"
	out_dir="$RUNS_ROOT/$run_date"
	if [ -f "$out_dir/summary.txt" ]; then
		echo "skip $run_date (already graded)" >&2
	else
		echo "grading window start=$start size=$WINDOW into $out_dir" >&2
		START_INDEX="$start" MAX_SERVERS="$WINDOW" MCTOP_JOBS=12 MCTOP_RUNS_DIR="$RUNS_ROOT" RUN_DATE="$run_date" bash "$SCRIPT_DIR/nightly.sh" >"$RUNS_ROOT/$run_date.log" 2>&1
		code=$?
		if [ "$code" -ne 0 ]; then
			echo "window $run_date failed exit $code" >&2
			exit 1
		fi
		count="$(jq 'length' "$out_dir/servers.json")"
		echo "window $run_date servers=$count" >&2
		if [ "$count" -le 2 ]; then
			echo "registry exhausted at start=$start" >&2
			break
		fi
	fi
	start=$((start + WINDOW))
done
