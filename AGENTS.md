# AGENTS.md

Project structure reference. Created for navigation by agents and developers.

## Reading order for a fresh session

A new session (or any agent) must read this file plus the full decision
records before reasoning about the codebase. `AGENTS.md` is only an index — it
does **not** carry the semantics. Read, in this order:

1. `AGENTS.md` — this file (project, conventions, safety rules).
2. `architecture.md` — the primary source of truth on the language/engine
   semantics: data model, reference-inheritance + `clone`, snippets, scopes,
   functions, built-in namespace, cross-layer visibility, parser/AST approach,
   error model, and debugging.
3. `architecture-stdlib.md` — the standard-library semantics on top of the
   engine: base objects (`game`, `verb`, `room`), the verb/command model
   (roles), grammatical morphology (`name`/`name_*`, `word`, `rn`,
   `decline_ru`, `.anima`), and the named constants `IM`, `ROD`, `DAT`, `VIN`,
   `TV`, `PR`.
4. `layout.md` — package layout; read if you need to locate code.

Always check `git status --short` to see uncommitted work before changing
anything, and back it up per the safety rule in `## Conventions`.

## Language notice

**All documentation in this repository must be written in English** — including
this file. Code identifiers, comments, and any technical writing follow English
as well.

**Final answers to the user are written in Russian.** The user is comfortable
reading English but finds switching languages uncomfortable, so replies to the
user are given in Russian even though the repo's documentation stays in English.
Reasoning about the design may happen in any language.

## About the project

A specialized declarative programming language in Go for an Interactive Fiction
(IF) engine. Two layers:

- **declarative data layer** — describes the world: objects, fields, inheritance
  (key/value dictionaries);
- **imperative code layer** — `{ ... }` snippets and `=>` functions, evaluated
  lazily when a field is read.

The language is called **Grife** (after the `.grife` file extension).

## Files in the repository

- `AGENTS.md` — this file.
- `layout.md` — the project layout: the grife library packages (`model`,
  `parser`, `executor`, `interpreter`, `builtin`, `serializer`) and the
  executables under `cmd/`.
- `architecture.md` — the recorded architectural decisions and language design.
  No code, decisions only. The primary source of truth on semantics: data model,
  reference-inheritance + `clone`, snippets, scopes, functions, built-in
  namespace, cross-layer visibility, parser/AST approach, project structure,
  error model, and debugging.
- `architecture-stdlib.md` — the recorded decisions for the **standard library**
  (`stdlib/`), the grife-defined game mechanics on top of the engine: the base
  objects (`game`, `verb`, `room`), the verb/command model (roles), and
  grammatical morphology (cases: `name`/`name_*`, `word`, `rn`,
  `decline_ru`). Complements `architecture.md`.
- `architecture-web.md` — the recorded decisions for the **hosting layer**: the
  shared session host + library index (`internal/web`) and the two front-ends
  over it — the web player (`cmd/server`) and the native desktop Wails client
  (`cmd/grife`).
- `i18n/*.json` — the front-end translation dictionaries (`en.json` baseline,
  `ru.json`, ...); hosted by the `i18n/` Go package. Add a language by adding a
  `.json` here.
- `examples/basic.grife` — a basic example of the language syntax: declaring
  objects `room:` (root) and `kitchen: room`, dot-fields, auto-detection of types,
  a lazy snippet with the expression `{.knives + .forks}` inside a string.
- `examples/testgame.grife` — a small playable Russian game used as a parser test
  input and as the default sample for the player.

## Directory layout

- `cmd/` — executables (each with its own `main.go`): `cmd/grifec` (the grife
  compiler), `cmd/congrife` (the console player), `cmd/server` (the HTTP web
  player: thin transport over `internal/web`) and `cmd/grife` (the native
  desktop player, a Wails build over `internal/web`, under the `wails` build
  tag).
- `internal/web/` — the shared, transport-agnostic core for the graphical
  front-ends: the game-session host (`session.go`), the library index + manifest
  merge (`library.go`) and the embedded front-end assets (`assets.go` /
  `assets/`). Both `cmd/server` and `cmd/grife` adapt it to their transport.
- `i18n/` — the embedded front-end translation catalog: `i18n.go` parses/serves
  the `*.json` dictionaries (`en.json` baseline, `ru.json`, ...). Add a language
  by dropping a new `.json` here; no Go changes.
- `model/` — in-memory state structures and the methods/functions that work on them.
- `parser/` — parses `.grife` files (`AddFile` / `Finalize`) into a `State`.
- `executor/` — analyses a user's command and returns result + debug + error.
- `interpreter/` — evaluates parsed grife code snippets.
- `builtin/` — implementations of the built-in functions exported to grife.
- `serializer/` — converts a state to/from GOB bytes (no file I/O; the player
  decides how to store/read the bytes).
- `highlight/vscode/` — the VS Code extension for syntax highlighting (TextMate
  grammar, built into a `.vsix`; see the rebuild rule below).
- `examples/` — `.grife` example files.

See `layout.md` for full details.

## Current state

The engine implementation (lexer, parser, AST, interpreter) does not exist yet —
that is the next step. `architecture.md` describes how it should be built.

## Conventions

- Language example files use the `.grife` extension.
- Examples live in `examples/` with meaningful names (`basic.grife`).
- All documentation is written in English (see the language notice above).
- **Do not edit the author's comments in `stdlib/stdru.grife` and
  `examples/testgame.grife`.** When the user asks to fix or change the code in
  these two files, leave the existing `#` comments exactly as the user wrote
  them. This is an explicit user preference.
- **Uncommitted work must never be lost to an experiment.** Before running any
  command that can overwrite or discard uncommitted changes (`git reset`,
  `git checkout`, `git restore`, `git clean`, `git stash pop` conflicts, an
  editor that rewrites a tracked file, etc.) — or that tests a "clean" state of
  the worktree — first back up **everything currently modified or untracked**.
  `git status --short` lists what that is. Copy the modified files (and any
  untracked files you care about) to a location outside the worktree, e.g.
  `/tmp/backups/<timestamp>/`, and note it. A safe snapshot is just:
  `mkdir -p /tmp/backups/$(date +%s) && git status --porcelain | sed 's/^...//' | xargs -I{} cp --parents {} /tmp/backups/$(date +%s)/`
  Prefer non-destructive experiments in the first place (a worktree via
  `git worktree add`, or a copy of the repo), so the working state is never put
  at risk. If something is lost anyway, reconstruct it from the backup before
  reporting failure.

## Recording architectural decisions

`architecture.md` (and `architecture-stdlib.md` for the standard library) are the
source of truth on semantics. **Record every relevant design decision there as
part of the same change — do not leave it only in code, comments, or tests.**

This applies whenever a change introduces or alters language/builtin/executor
semantics, for example: a new built-in function (`error`, `exit`, ...), how a
value renders to a string (e.g. an object reference stringifies to its
identifier), a new hook or verb role, the error model, or `Result` field
semantics. These files are decision records: no code, semantics only.

## VS Code highlight extension and the rebuild rule

The VS Code extension under `highlight/vscode/` provides TextMate syntax
highlighting from `highlight/vscode/syntaxes/grife.tmLanguage.json`. It ships as
a pre-built `*.vsix` archive in that folder, which is a snapshot taken at build
time.

**Whenever you change the highlighting logic** — any pattern in
`grife.tmLanguage.json`, or otherwise any extension source under
`highlight/vscode/` (`package.json`, `language-configuration.json`,
`sample.grife`) — **rebuild the VSIX** so the shipped archive stays in sync.
Do it right away with:

```bash
highlight/vscode/build.sh
```

This regenerates `highlight/vscode/Grife-<version>.vsix`. See the
`build-grife-vsix` skill for full instructions and how to verify the rebuilt
archive matches the current grammar.

## Reminder: keep README.md's completed-features list in sync

Before reporting a finished milestone, remind the user to update
`README.md`'s list of completed project parts. The user updates it by hand and
keeps forgetting to do so before committing. Do **not** edit `README.md`
yourself; just bring the reminder up when a milestone is completed.

## Agent behavior rules

- **Never commit changes yourself** — let the user make commits. Check `git status --short`
  before any write operation, and wait for explicit instruction to commit.
- **Always update index files when architecture documents change**:
  - When editing `architecture.md`, `architecture-stdlib.md`, or `architecture-web.md`,
    you MUST also update the corresponding index file in `index/`.
  - This keeps navigation quick-ref docs in sync with source docs.
  - Add new index entries if a new architecture document is created.

## Index maintenance rule

- Files in `index/` are read-only references that must be kept in sync:
  - `architecture-index.md` — mirrors `architecture.md`
  - `stdlib-index.md` — mirrors `architecture-stdlib.md`  
  - `web-index.md` — mirrors `architecture-web.md`
- Before committing any change to an architecture document, ensure its index file is updated.