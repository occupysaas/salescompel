#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
case "${1:-}" in
  --group)
    [ "$#" -ge 2 ] || exit 1
    shift
    set -- group "$@"
    ;;
  --combine)
    shift
    set -- combine "$@"
    ;;
  --list|--json) ;;
  *) set -- full "$@" ;;
esac
exec compat/clients/node/node_modules/.bin/tsx compat/clients/node/src/candidate-acceptance-command.ts "$@"
