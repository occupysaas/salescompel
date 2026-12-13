#!/bin/sh
set -eu

mode=${1:?expected schedule, release or dispatch}
sha=${2:?expected SHA}
case "$mode" in
  dispatch) echo run=true; exit 0 ;;
  schedule|release) ;;
  *) echo "Unknown mode: $mode" >&2; exit 2 ;;
esac

latest() {
  if result=$(gh run list --workflow full.yml --branch main --limit 1 "$@" \
      --json headSha,conclusion,status,databaseId 2>&1); then
    printf '%s\n' "$result"
  else
    case "$result" in
      *'HTTP 404: workflow full.yml not found on the default branch'*) echo '[]' ;;
      *) printf '%s\n' "$result" >&2; return 1 ;;
    esac
  fi
}

if [ "$mode" = release ]; then
  if [ -n "$(scripts/ci-full-green.sh "$sha")" ]; then echo run=false; else echo run=true; fi
  exit 0
else
  green=$(latest --status success)
  red=$(latest --status failure)
  runs=$(printf '%s\n' "$green" "$red" | jq -sc 'add | sort_by(.databaseId) | reverse')
fi
jq -r --arg sha "$sha" 'if .[0].headSha == $sha then "run=false" else "run=true" end' <<EOF_RUNS
$runs
EOF_RUNS
