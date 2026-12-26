#!/usr/bin/env bash
#
# Build the native desktop grife player (Wails) for Linux.
#
# The GUI is a Wails app compiled under the `wails` build tag (see cmd/grife and
# architecture-web.md §6). It needs cgo and the Linux webview headers, so a
# plain `go build ./...` deliberately builds a fallback stub instead — use this
# script (or `go build -tags wails ./cmd/grife`) to get the real window.
#
# Native dependencies (once):
#     sudo apt install libgtk-3-dev libwebkit2gtk-4.0-dev
#
# Output binary: build/grife  (build/ is git-ignored).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT"

OUT="build/grife"

# --- derive the version string (same rules as build_linux.sh) -----------------
#   <latest-tag>-<short-hash>     e.g. v0.1.2-aaaaaaaa
#   <tag>                         (hash dropped when HEAD is exactly at that tag)
#   <short-hash>                  (when no tag exists yet)
# with a -dirty suffix appended whenever the worktree has uncommitted changes.
VERSION="$(git describe --tags --abbrev=0 2>/dev/null || true)"
HASH="$(git rev-parse --short=8 HEAD)"
if [ -n "$VERSION" ]; then
    VERSION="$VERSION-$HASH"
else
    VERSION="$HASH"
fi
if EXACT="$(git describe --tags --exact-match 2>/dev/null || true)" && [ -n "$EXACT" ]; then
    VERSION="$EXACT"
fi
if [ -n "$(git status --porcelain)" ]; then
    VERSION="$VERSION-dirty"
fi

# The Linux Wails build needs the webkit2gtk-4.0 development headers; fail early
# with install guidance instead of a confusing cgo error. If pkg-config itself is
# missing we skip the check and let the build report the failure.
if command -v pkg-config >/dev/null 2>&1 && ! pkg-config --exists webkit2gtk-4.0; then
    echo "building the GUI needs the webkit2gtk-4.0 headers:" >&2
    echo "    sudo apt install libgtk-3-dev libwebkit2gtk-4.0-dev" >&2
    exit 1
fi

mkdir -p build
printf 'version %s\n' "$VERSION"
echo "building Linux GUI -> $OUT"
# `wails` selects our desktop entry point (main_wails.go); `production` is Wails'
# own tag that compiles the real window (without it Wails installs a stub that
# errors at runtime — the same tag `wails build` adds automatically).
CGO_ENABLED=1 go build -tags "wails production" -ldflags "-X main.version=$VERSION" -o "$OUT" ./cmd/grife
echo "done: $OUT"