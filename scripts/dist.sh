#!/usr/bin/env bash
# Build release archives using GNU tar, gzip and sha256sum.
set -euo pipefail
cd "$(dirname "$0")/.."
export LC_ALL=C
version=${1:?usage: scripts/dist.sh VERSION}
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]+)?$ ]] || exit 2
commit=$(git rev-parse HEAD)
epoch=$(git show -s --format=%ct "$commit")
date=$(git show -s --format=%cI "$commit")
export SOURCE_DATE_EPOCH="$epoch"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
npm ci --prefix web --ignore-scripts
npm ci --prefix compat/clients/node --ignore-scripts
npm --prefix web run build
mkdir -p dist
archives=()
for platform in linux/amd64 linux/arm64 darwin/arm64; do
  os=${platform%/*}
  arch=${platform#*/}
  name="salescompel_${version}_${os}_${arch}"
  dir="$work/$name"
  mkdir -p "$dir/web"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -buildvcs=false \
    -ldflags "-s -w -buildid= -X salescompel/internal/buildinfo.Version=$version -X salescompel/internal/buildinfo.Commit=$commit -X salescompel/internal/buildinfo.Date=$date" \
    -o "$dir/salescompel" ./cmd/salescompel
  cp -R web/dist "$dir/web/"
  cp LICENSE NOTICE THIRD_PARTY_NOTICES.md README.md CHANGELOG.md "$dir/"
  mkdir "$dir/licenses"
  GOOS="$os" GOARCH="$arch" scripts/go-licenses.sh > "$dir/licenses/go.txt"
  node web/scripts/licenses.mjs > "$dir/licenses/web.txt"
  find "$dir" -type f -exec chmod 644 {} +
  find "$dir" -type d -exec chmod 755 {} +
  chmod 755 "$dir/salescompel"
  tar --sort=name --format=gnu --owner=0 --group=0 --numeric-owner \
    --mtime="@$epoch" -C "$work" -cf - "$name" | gzip -9n > "$work/$name.tar.gz"
  archives+=("$name.tar.gz")
done
(cd "$work" && sha256sum "${archives[@]}" > SHA256SUMS)
for archive in "${archives[@]}" SHA256SUMS; do mv "$work/$archive" dist/; done
