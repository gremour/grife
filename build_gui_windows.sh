#!/usr/bin/env bash
#
# Cross-build the native desktop grife player (Wails) for Windows.
#
# The GUI is a Wails app compiled under the `wails` build tag (see cmd/grife and
# architecture-web.md §6). Windows builds use WebView2, loaded at runtime, so a
# Linux machine can cross-compile them — but the build is cgo, so it needs a
# mingw-w64 cross-compiler (once):
#     sudo apt install gcc-mingw-w64-x86-64
#
# Output binary: build/grife.exe  (build/ is git-ignored).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT"

OUT="build/grife.exe"

# --- derive the version string (same rules as build_windows.sh) ----------------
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

# x86_64 cross-compiler from mingw-w64. Adjust CC here if you installed a
# different triplet.
CC_X64="x86_64-w64-mingw32-gcc"
if ! command -v "$CC_X64" >/dev/null 2>&1; then
    echo "$CC_X64 not found." >&2
    echo "A Wails Windows build from Linux needs the mingw-w64 cross-compiler:" >&2
    echo "    sudo apt install gcc-mingw-w64-x86-64" >&2
    exit 1
fi

mkdir -p build
printf 'version %s\n' "$VERSION"
echo "cross-building Windows GUI -> $OUT"
# `wails` selects our desktop entry point (main_wails.go); `production` is Wails'
# own tag that compiles the real window (without it Wails installs a stub that
# errors at runtime — the same tag `wails build` adds automatically).
# -H windowsgui: a GUI app, so do not spawn a visible console window.
GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC="$CC_X64" \
    go build -tags "wails production" -ldflags "-X main.version=$VERSION -H windowsgui" -o "$OUT" ./cmd/grife
echo "done: $OUT"