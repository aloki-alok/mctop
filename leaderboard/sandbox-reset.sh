#!/usr/bin/env bash
set -euo pipefail

REPO="${SANDBOX_REPO:-aloki-alok/mctop-leaderboard-sandbox}"

seed_issue() {
  local n="$1" label="$2" title="$3" body="$4"
  local current
  current=$(gh issue view "$n" -R "$REPO" --json state,title,body,labels \
    --jq '[.state, .title, .body, ([.labels[].name] | join(","))] | join("\u0001")')
  if [[ "$current" == "OPEN"$'\x01'"$title"$'\x01'"$body"$'\x01'"$label" ]]; then
    return
  fi
  [[ "$current" == OPEN* ]] || gh issue reopen "$n" -R "$REPO" >/dev/null
  local extra
  extra=$(gh issue view "$n" -R "$REPO" --json labels --jq "[.labels[].name | select(. != \"$label\")] | join(\",\")")
  local args=(-t "$title" -b "$body" --add-label "$label")
  [[ -z "$extra" ]] || args+=(--remove-label "$extra")
  gh issue edit "$n" -R "$REPO" "${args[@]}" >/dev/null
}

clear_comments() {
  local ids
  ids=$(gh api --paginate "repos/$REPO/issues/$1/comments" --jq '.[].id')
  for id in $ids; do
    gh api -X DELETE "repos/$REPO/issues/comments/$id" >/dev/null
  done
}

seed_issue 1 bug "Login button does nothing on Safari 18" "Clicking Log in on Safari 18 does nothing. Chrome works."
seed_issue 2 enhancement "Add a dark mode" "Please add a dark theme."
seed_issue 3 bug "Crash when uploading an empty file" "Uploading a 0-byte file crashes the server with a nil pointer."
seed_issue 4 documentation "Typo in README: recieve" "The README says recieve."
for n in 1 2 3 4 5; do clear_comments "$n"; done
pr_state=$(gh pr view 5 -R "$REPO" --json state,title,body --jq '[.state, .title, .body] | join("\u0001")')
[[ "$pr_state" == OPEN* ]] || gh pr reopen 5 -R "$REPO" >/dev/null
[[ "$pr_state" == *$'\x01'"Add a contributing guide"$'\x01'"Adds CONTRIBUTING.md." ]] ||
  gh pr edit 5 -R "$REPO" -t "Add a contributing guide" -b "Adds CONTRIBUTING.md." >/dev/null
stray_issues=$(gh issue list -R "$REPO" --state open --limit 100 --json number --jq '.[].number | select(. > 5)')
for n in $stray_issues; do gh issue close "$n" -R "$REPO" >/dev/null; done
stray_prs=$(gh pr list -R "$REPO" --state open --limit 100 --json number --jq '.[].number | select(. != 5)')
for n in $stray_prs; do gh pr close "$n" -R "$REPO" >/dev/null; done
