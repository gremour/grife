#!/usr/bin/env bash
# Build grifec and congrife for Windows (amd64) into ./build.
#
# The release version is derived from git and stamped into the binaries:
#   <latest-tag>-<short-hash>     e.g. v0.1.0-deadbeef
#   <tag>                         (hash dropped when HEAD is exactly at that tag)
#   <short-hash>                  (when no tag exists yet)
# with a -dirty suffix appended whenever the worktree has uncommitted changes.
set -euo pipefail

cd "$(dirname "$0")"

# --- derive the version string into a variable ---------------------------------
VERSION="$(git describe --tags --abbrev=0 2>/dev/null || true)"
HASH="$(git rev-parse --short=8 HEAD)"
if [ -n "$VERSION" ]; then
    VERSION="$VERSION-$HASH"
else
    VERSION="$HASH"
fi
# If a tag hangs exactly on HEAD, drop the hash.
if EXACT="$(git describe --tags --exact-match 2>/dev/null || true)" && [ -n "$EXACT" ]; then
    VERSION="$EXACT"
fi
# Uncommitted changes make the build dirty.
if [ -n "$(git status --porcelain)" ]; then
    VERSION="$VERSION-dirty"
fi

mkdir -p build
printf 'version %s\n' "$VERSION"

GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "-X main.version=$VERSION" -o build/grifec.exe ./cmd/grifec
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "-X main.version=$VERSION" -o build/congrife.exe ./cmd/congrife

printf 'built build/grifec.exe and build/congrife.exe (%s)\n' "$VERSION"