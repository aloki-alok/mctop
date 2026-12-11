#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"
: "${OPENROUTER_API_KEY:?set OPENROUTER_API_KEY}"
export OPENAI_API_KEY="$OPENROUTER_API_KEY"
export OPENAI_BASE_URL="https://openrouter.ai/api/v1"
GITHUB_TOKEN="$(gh auth token)"
export GITHUB_TOKEN

MCTOP="${MCTOP:-mctop}"
BUDGET_USD="${BUDGET_USD:-25}"
SERVERS=(${SERVERS:-github deepwiki context7 mslearn})
MODELS=(
  openai:anthropic/claude-haiku-5.5
  openai:openai/gpt-5.4-mini
  openai:google/gemini-3.7-flash
  openai:deepseek/deepseek-v4.1-flash
)
model_flags=()
for m in "${MODELS[@]}"; do model_flags+=(--model "$m"); done

mkdir -p results
spent=0
for s in "${SERVERS[@]}"; do
  if awk -v a="$spent" -v b="$BUDGET_USD" 'BEGIN { exit !(a >= b) }'; then
    echo "stopped before $s: spent \$$spent of \$$BUDGET_USD" >&2
    exit 1
  fi
  echo "== $s" >&2
  "$MCTOP" eval "$s.yaml" "${model_flags[@]}" --report json \
    | jq --arg server "$s" --arg version "$("$MCTOP" --version 2>/dev/null || echo dev)" --arg at "$(date -u +%Y-%m-%dT%H:%M:%SZ)" '{
        server: $server, mctop: $version, ran_at: $at,
        stats: .stats,
        failures: [.runs[] | select(.pass | not) | {task, model, run: (.index + 1), kind: .failure.kind, detail: .failure.detail}]
      }' > "results/$s.json.tmp"
  mv "results/$s.json.tmp" "results/$s.json"
  cost=$(jq '[.stats[] | (.avg_cost_usd // 0) * .runs] | add' "results/$s.json")
  spent=$(awk -v a="$spent" -v b="$cost" 'BEGIN { printf "%.4f", a + b }')
  echo "$s cost \$$cost, total \$$spent" >&2
done
