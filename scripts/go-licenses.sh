#!/usr/bin/env bash
# Print the licence texts of Go and of every module in the salescompel binary,
# for the current GOOS and GOARCH.
set -euo pipefail
cd "$(dirname "$0")/.."
export LC_ALL=C

section() { # title, file...
  printf '%s\n%s\n\n' "$1" '----------------------------------------'
  shift
  cat -- "$@"
  printf '\n\n'
}

golicense="$(go env GOROOT)/LICENSE"
# Some Linux packages of Go keep the licence here instead.
[[ -f "$golicense" ]] || golicense=/usr/share/licenses/go/LICENSE
section 'The Go standard library and runtime' "$golicense"

modules=$(go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/salescompel | sort -u)
while read -r path version dir; do
  [[ -n "$path" ]] || continue
  files=()
  for f in "$dir"/LICENSE* "$dir"/LICENCE* "$dir"/COPYING* "$dir"/NOTICE* "$dir"/PATENTS*; do
    if [[ -f "$f" ]]; then files+=("$f"); fi
  done
  if ((${#files[@]} == 0)); then
    echo "go-licenses: no licence file in $path $version" >&2
    exit 1
  fi
  section "$path $version" "${files[@]}"
done <<<"$modules"
