#!/usr/bin/env bash
#
# Build the Grife VS Code syntax-highlighting extension into a VSIX.
#
# Usage:
#   highlight/vscode/build.sh [--out DIR]
#
# The script installs @vscode/vsce into a stable per-user cache
# (~/.cache/grife-vsce) so subsequent runs are near-instant, and emits the
# freshly built VSIX into the extension folder (unless --out is given).
#
# .vscodeignore excludes *.vsix and build.sh from the package, so a stale build
# cannot be nested into the next one and the build tooling stays out of the
# archive.
#
# The extension sources are syntaxes/grife.tmLanguage.json,
# language-configuration.json, package.json, and sample.grife. If any of them
# change (especially the grammar), re-run this script so the published VSIX
# stays in sync (see AGENTS.md).

set -euo pipefail

# Resolve the extension directory (the folder containing this script).
EXT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
OUT_DIR="${EXT_DIR}"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --out)
      OUT_DIR="$2"
      shift 2
      ;;
    *)
      echo "Unknown argument: $1" >&2
      echo "Usage: $0 [--out DIR]" >&2
      exit 2
      ;;
  esac
done

# A stable cache so we do not reinstall vsce on every run.
# Pinned to $HOME/.cache rather than reading an ambient CACHE_DIR, which may
# point to a root-owned directory the current user cannot write to.
CACHE_DIR="${HOME}/.cache/grife-vsce"
VSCE_BIN="${CACHE_DIR}/node_modules/.bin/vsce"

if [[ ! -x "${VSCE_BIN}" ]]; then
  echo "Installing @vscode/vsce into ${CACHE_DIR} ..."
  mkdir -p "${CACHE_DIR}"
  pushd "${CACHE_DIR}" >/dev/null
  if [[ ! -f package.json ]]; then
    npm init -y >/dev/null
  fi
  npm install @vscode/vsce >/dev/null
  popd >/dev/null
fi

PKG_NAME="$(node -e "console.log(require('${EXT_DIR}/package.json').name)" 2>/dev/null)" || PKG_NAME="Grife"
PKG_VER="$(node -e "console.log(require('${EXT_DIR}/package.json').version)" 2>/dev/null)" || PKG_VER="0.1.0"
BUILT="${EXT_DIR}/${PKG_NAME}-${PKG_VER}.vsix"

echo "Packaging VSIX from ${EXT_DIR} into ${OUT_DIR} ..."
mkdir -p "${OUT_DIR}"
(
  cd "${EXT_DIR}"
  "${VSCE_BIN}" package --allow-missing-repository --out "${BUILT}" </dev/null
)

if [[ "${OUT_DIR}" != "${EXT_DIR}" ]]; then
  cp "${BUILT}" "${OUT_DIR}/$(basename "${BUILT}")"
  rm -f "${BUILT}"
fi

echo "Done. VSIX written to ${OUT_DIR}."