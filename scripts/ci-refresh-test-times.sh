#!/usr/bin/env bash
# Rewrites ci/go-test-times.json from a green run that ran every Go group (a
# full suite, or a platform run with full-ci). The times are corrected for each
# runner's speed, using the times already in the file. Usage:
#   scripts/ci-refresh-test-times.sh <run-id>
set -euo pipefail
cd "$(dirname "$0")/.."
run=${1:?usage: ci-refresh-test-times.sh <run-id>}
conclusion=$(gh run view "$run" --json conclusion --jq .conclusion)
if [[ "$conclusion" != success ]]; then
  echo "run $run is not a success: ${conclusion:-unfinished}" >&2
  exit 1
fi
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
gh run download "$run" --dir "$dir" --pattern 'acceptance-*'
compat/clients/node/node_modules/.bin/tsx \
  compat/clients/node/src/candidate-acceptance-go-times.ts "$dir" ci/go-test-times.json
