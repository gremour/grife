---
name: Build Grife VSIX
description: Rebuild the Grife VS Code syntax-highlighting extension into a VSIX after editing grammar or extension sources. Run this whenever highlight/vscode/syntaxes/grife.tmLanguage.json, language-configuration.json, package.json, or sample.grife change.
---

# Build the Grife VSIX

The Grife language server has a VS Code extension under `highlight/vscode/`
that provides TextMate syntax highlighting. It is shipped as a `.vsix` archive.

Rebuild it whenever any extension source changes — most often the grammar file
`syntaxes/grife.tmLanguage.json`. If you edited highlighting logic (any pattern
in the grammar), you currently **must** rebuild the VSIX, because it packages a
snapshot of the grammar taken at build time. See AGENTS.md.

## Build

One command:

```bash
highlight/vscode/build.sh
```

This installs `@vscode/vsce` into a per-user cache on first run, then packages
the VSIX into `highlight/vscode/Grife-<version>.vsix`.

- To output elsewhere use `highlight/vscode/build.sh --out /path/to/dir`.
- `.vscodeignore` already excludes `*.vsix` and `build.sh`, so a stale build is
  never nested into the next one, and the build tooling stays out of the archive.

## Verify

1. Confirm the packaged grammar is up to date — it must match the source:

   ```bash
   unzip -p highlight/vscode/Grife-0.1.0.vsix extension/syntaxes/grife.tmLanguage.json \
     | diff - highlight/vscode/syntaxes/grife.tmLanguage.json
   ```

   (No output means identical.)

2. Check the archive contains no stray files (no nested `.vsix`, no `build.sh`):

   ```bash
   unzip -l highlight/vscode/Grife-0.1.0.vsix
   ```