#!/usr/bin/env bash
# Build offline release packages for x86_64 and ARM64 into dist/.
# Usage: ./scripts/build-release.sh [version]   (default: 1.0.2)
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION="${1:-${VERSION:-1.0.2}}"
rm -rf dist
mkdir -p dist
for arch in amd64 arm64; do
  stage=$(mktemp -d)
  pkg="$stage/unbar-dashboard-${VERSION}-linux-${arch}"
  mkdir -p "$pkg"
  (cd core && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath \
    -ldflags="-s -w" -o "$pkg/unbar-dashboard" ./cmd/unbar-dashboard)
  cp packaging/install.sh packaging/uninstall.sh README.md LICENSE CHANGELOG.md "$pkg/"
  chmod +x "$pkg/install.sh" "$pkg/uninstall.sh" "$pkg/unbar-dashboard"
  tar -czf "dist/unbar-dashboard-linux-${arch}.tar.gz" -C "$stage" "unbar-dashboard-${VERSION}-linux-${arch}"
  rm -rf "$stage"
done
(cd dist && sha256sum ./*.tar.gz | sed 's| \./| |' > SHA256SUMS)
ls -lh dist
cat dist/SHA256SUMS
