#!/bin/sh
# Print the head SHA of the newest main full.yml run whose combine job passed.
# A nightly run that skipped the suite is recorded as success, so the run
# conclusion alone is not enough. Optional argument: only runs on this commit.
set -eu

if ! runs=$(gh run list --workflow full.yml --branch main --status success --limit 20 \
    ${1:+--commit "$1"} --json headSha,databaseId 2>&1); then
  case "$runs" in
    *'HTTP 404: workflow full.yml not found on the default branch'*) exit 0 ;;
    *) printf '%s\n' "$runs" >&2; exit 1 ;;
  esac
fi
for id in $(printf '%s\n' "$runs" | jq -r '.[].databaseId'); do
  passed=$(gh api "repos/{owner}/{repo}/actions/runs/$id/jobs?per_page=100" \
    --jq 'any(.jobs[]; .name == "combine" and .conclusion == "success")')
  if [ "$passed" = true ]; then
    printf '%s\n' "$runs" | jq -r --argjson id "$id" '.[] | select(.databaseId == $id) | .headSha'
    exit 0
  fi
done
