# AGENTS.md

Project structure reference. Created for navigation by agents and developers.

## Language notice

**All documentation in this repository must be written in English** — including
this file. Code identifiers, comments, and any technical writing follow English
as well.

**Final answers to the user are written in Russian.** The user is comfortable
reading English but finds switching languages uncomfortable, so replies to the
user are given in Russian even though the repo's documentation stays in English.
Reasoning about the design may happen in any language.

The user sometimes types typos: keys drift or drop (`т`/`н` / `n`/`y`), and
occasionally a wrong letter creeps in. These rarely obscure
meaning, but pay attention when a typo could change a significant word (e.g.
`none`, `name`, `int`).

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
  objects (`__game`, `__verb`, `room`), the verb/command model (roles and
  clauses), and grammatical morphology (cases: `name`/`name_*`, `adj_*`,
  `name_format`, `render_name`, `decline_ru`). Complements `architecture.md`.
- `examples/basic.grife` — a basic example of the language syntax: declaring
  objects `room:` (root) and `kitchen: room`, dot-fields, auto-detection of types,
  a lazy snippet with the expression `{.knives + .forks}` inside a string.
- `examples/features.grife` — a didactic tour of the language's features.

## Directory layout

- `cmd/` — executables (each with its own `main.go`): `cmd/grifec` (the grife
  compiler) and `cmd/congrife` (the console player).
- `model/` — in-memory state structures and the methods/functions that work on them.
- `parser/` — parses `.grife` files (`AddFile` / `Finalize`) into a `State`.
- `executor/` — analyses a user's command and returns result + debug + error.
- `interpreter/` — evaluates parsed grife code snippets.
- `builtin/` — implementations of the built-in functions exported to grife.
- `serializer/` — converts a state to/from GOB bytes (no file I/O; the player
  decides how to store/read the bytes).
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

## Reminder: keep README.md's completed-features list in sync

Before reporting a finished milestone, remind the user to update
`README.md`'s list of completed project parts. The user updates it by hand and
keeps forgetting to do so before committing. Do **not** edit `README.md`
yourself; just bring the reminder up when a milestone is completed.