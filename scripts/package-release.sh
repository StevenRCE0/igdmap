#!/usr/bin/env bash
# Build static release archives for all supported platforms.
# Usage: scripts/package-release.sh [version]
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

VERSION="${1:-${VERSION:-dev}}"
DIST="${DIST:-dist}"
RELEASE_DIR="${RELEASE_DIR:-$DIST/release}"
PKG="./cmd/igdmap"
LDFLAGS="-s -w -X igdmap/internal/cli.version=${VERSION}"

rm -rf "$RELEASE_DIR"
mkdir -p "$DIST" "$RELEASE_DIR"

build_one() {
  local goos="$1"
  local goarch="$2"
  local bin_name="igdmap"
  if [[ "$goos" == "windows" ]]; then
    bin_name="igdmap.exe"
  fi

  local stage
  stage="$(mktemp -d)"
  local folder="igdmap-${VERSION}-${goos}-${goarch}"
  local payload="$stage/$folder"
  mkdir -p "$payload"

  echo "building ${goos}/${goarch} (${VERSION})"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
    go build -trimpath -ldflags "$LDFLAGS" -o "$payload/$bin_name" "$PKG"

  cp README.md "$payload/"
  cp igdmap.example.toml "$payload/"
  if [[ -f LICENSE ]]; then
    cp LICENSE "$payload/"
  elif [[ -f LICENSE.md ]]; then
    cp LICENSE.md "$payload/"
  fi

  if [[ "$goos" == "windows" ]]; then
    (
      cd "$stage"
      zip -qr "$ROOT/$RELEASE_DIR/${folder}.zip" "$folder"
    )
  else
    tar -C "$stage" -czf "$RELEASE_DIR/${folder}.tar.gz" "$folder"
  fi
  rm -rf "$stage"
}

build_one linux amd64
build_one linux arm64
build_one darwin amd64
build_one darwin arm64
build_one windows amd64
build_one windows arm64

(
  cd "$RELEASE_DIR"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum igdmap-"${VERSION}"-* > SHA256SUMS
  else
    shasum -a 256 igdmap-"${VERSION}"-* > SHA256SUMS
  fi
)

echo "release artifacts in $RELEASE_DIR:"
ls -l "$RELEASE_DIR"
