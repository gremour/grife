# Grife — project structure

This document records the layout of the grife package and its companion
executables. It describes the responsibilities of each component and how they fit
together, so that the codebase stays consistent as it grows.

The design goal: **grife is a library** that any game player implementation can
import. Interactive players (a terminal player, a future web player, ...) are
separate executables that use the library. Each executable has its `main` under
`cmd/`.

> The engine's own architecture (language, parser, interpreter, executor,
> serializer) is recorded in `architecture.md`; the standard library design
> (base game objects, verbs/roles/clauses, cases) in `architecture-stdlib.md`;
> the hosting layer (web server + native desktop client) in
> `architecture-web.md`.

> **Terminology: `executor` vs `player`.** The **executor** is the library
> component that analyses a **single** user command and returns its result (see
> below). It is a stateless, per-command step and does **not** own the game loop.
> The **player** is an executable file (its own `main`) that uses the library:
> it owns the game loop — it obtains the game state, validates it, reads each
> input line and passes it verbatim to the executor, then routes the result to the
> user. It also decides how the state is persisted, by asking the serializer for
> GOB bytes and storing them wherever it wants (a file, a database, over the
> network).

## Directory layout

```
cmd/
  grifec/
    main.go          # the grife compiler: .grife sources -> validated .grifegm game
  congrife/
    main.go          # the console player: loads a release .grifegm game and plays it
  server/
    main.go          # the web player host: serves the game library + per-game sessions over HTTP
    web.go           # HTTP transport adapter over internal/web (routes, JSON/HTML rendering)
  grife/
    main.go          # the native desktop player: a Wails build of the web player (cmd/grife)
i18n/
  i18n.go            # embeds + serves the front-end translation catalog; adds a language = adds a .json
  en.json, ru.json   # translation dictionaries (English is the baseline)
internal/
  web/
    session.go       # shared game-session host: one game, per-turn execution (transport-agnostic)
    library.go       # shared library index over a folder of .grifegm games + manifest merge
    assets.go        # embedded static assets (library + player pages) exposed to all transports
    assets/          # index.tmpl, player.tmpl, player.js, style.css, i18n.js & theme.js (shared helpers)
model/
  ...                # structures for the in-memory state + methods/functions
parser/
  ...                # parses .grife files:   []byte forms -> State
executor/
  ...                # analyses one user command (string) -> (result, debug, error)
interpreter/
  ...                # evaluates parsed grife code snippets
builtin/
  ...                # implementations of the built-in functions
serializer/
  ...                # convert a state <-> GOB (no file I/O; that is the player's job)
```

## Package responsibilities

### `cmd/`

Executables only. Every `cmd/<name>/main.go` is the entry point of one binary.
**`cmd/grifec`** is the grife compiler: it validates and packs `.grife` sources
into a release `.grifegm` game (a GOB-serialized state).
**`cmd/congrife`** is the console player: it loads a `.grifegm` file, validates it,
and runs the interactive game loop (executor per command). **`cmd/server`** is the
web player: a thin HTTP transport over the shared `internal/web` core (library
page + per-game sessions, plus game upload over `POST /api/upload`).
**`cmd/grife`** is the native desktop player — a Wails
build that drives the same `internal/web` core over Wails bindings instead of
HTTP. The two share their session host and static assets via `internal/web`; see
`architecture-web.md`.

### `internal/web`

The transport-agnostic core shared by the graphical front-ends (`cmd/server` and
`cmd/grife`). It holds the game-session host (`session.go`), the library index
over a folder of released `.grifegm` games with manifest merge (`library.go`),
and the embedded static assets exposed to all transports (`assets.go` /
`assets/`). Neither the HTTP handlers nor the Wails bindings reimplement game
logic — they are thin adapters over this package (architecture-web.md §3, §6).

### `i18n`

The embedded translation catalog for the graphical front-ends. The message
dictionaries live as JSON files in this same directory (`en.json`, `ru.json`,
...); `i18n.go` parses and embeds them and exposes `All() Catalog` (languages,
default, and per-language dictionaries). The front-ends translate **client-side**
from a shared helper (`internal/web/assets/i18n.js`); the Go side just ships the
catalog — over `/api/i18n.json` (server) or the `App.I18nCatalog` binding
(desktop). **Adding a language = dropping a new `.json` into this folder**: no Go
changes. The English file is the baseline; other languages only override the
keys they translate, and missing keys fall back to English. Messages may be a
string or a CLDR plural map (`one`/`few`/`many`/`other`) keyed by count; plural
selection happens in the front-end via `Intl.PluralRules`. See
`architecture-web.md §10`.

### `model`

The **structures that hold the in-memory state**, plus the methods and functions
to work with them (read, inspect, mutate). This is the shared foundation that the
other components operate on.

### `parser`

Parses grife files. It accepts the raw file bytes and produces a `State`.

- `AddFile(name string, data []byte) error` — feed one file; `name` is used for
  diagnostics (file : line : col).
- `Finalize() (State, error)` — after all files are added, build the initial
  game state, including parse-time checks (cycles are rejected; diamond
  inheritance is allowed and resolves left-to-right).
- The resulting `State` must be printable in a human-readable form.

### `executor`

Analyses a **single** user command and runs it. Its job is to turn one command
line (`string`) into a result, its debug output, and an error. It is stateless
and does **not** own the game loop — that is the player's job.

- `Validate(state) error` — release/start-time check that the state is playable
  (a `player` object — the stdlib `player` base, customised via `!player:` — with
  a `.location` pointing at an existing room). Called by
  `congrife` on startup and by `grifec` at build time.
- `Step(state, cmd string) *Result` — runs one command; `Result{Text, Debug, Err,
  Exit}`.
  - `Text` — the text to show on stdout (what the verb's `do` returned).
  - `Debug` — separate debug output that grife code may have produced (via the
    `debug()` built-in). Kept apart from `Text` so the caller can route it
    wherever it wants; the console player prints it to stdout under `-v`.
  - `Err` — a command that could not be executed (no working `do`, a runtime
    error, or a missing `game`/unknown_verb/unknown_noun hook so an unresolved
    verb/subject fell back to an error, ...). Printed to stdout, prefixed
    `[ERROR]` (the player routes no errors to stderr).
  - `Exit` — set when the executed verb's code called the `exit` builtin (the
    game asked to end after this turn); the player stops the loop.
  When a command's verb or subject is not found, the executor calls the game's
  `game.unknown_verb`/`game.unknown_noun` hook (on the `game` object) so the game
  phrases its own "I don't understand" message, falling back to a default `Err`
  only when no hook exists.

Current parsing is deliberately minimal: whitespace is compacted, the first word
is the verb (looked up among `verb` descendants by `name` or a `syn` alias),
the rest are
subjects (looked up among all objects by `name`). No conjunctions, prepositions,
or grammatical cases yet.

### `interpreter`

Evaluates parsed grife code snippets. It takes the state and a reference to a
parsed snippet and returns the snippet's return value.
- Input: `state` + a reference to a parsed snippet.
- Output: the snippet's return value.

### `builtin`

Implementations of the **built-in functions** — those that are exported by
default and available in grife (`len`, `clone`, `get`, `set`, `keys`,
`contains`, `type_of`, `is_array`, conversions, `debug`, `print`, `find_by_ancestor`, `id`, ...).
The engine core stays abstract about how a built-in works; it only knows that the
name exists.

### `serializer`

Converts a `State` to / from the Go **GOB** encoding. It does **no** file I/O: it
works purely in memory, turning a state into bytes and bytes back into a state.
Where and how those bytes are stored (a file, a database, over the network) is
entirely the player's decision.

- `Marshal(state *State) ([]byte, error)` — serialize a state to GOB bytes.
- `Unmarshal(data []byte) (*State, error)` — deserialize GOB bytes back into a
  state.

Serializing is entirely the player's / serializer's concern; grife itself (the
data and code layers) knows nothing about it.

## Data flow

```
.grife files --(parser.AddFile / parser.Finalize)--> State --(grifec: executor.Validate + serializer.Marshal)--> GOB bytes
                                                                                                                      |
new game / saved game --(serializer.Unmarshal)--> State <-----------------------------------------------------------+
                                                          |
                                                          v
                                congrife (owns the loop):
                                  reads a line, calls executor.Step(state, line)
                                                          |
                          +-------------------------------+------------------+
                          |  Result{Text, Debug, Err, Exit}                  |
                          v                                                  |
              stdout: Text (+ Debug when -v)                  stderr: Err    |
              congrife stops when the command called `exit`                 |
                          |                                                  v
                          |                                           interpreter (state, snippet) --> return value
                          |                                           builtin (backed by the same state)
                          +--> congrife serializes state (serializer.Marshal -> GOB) when saving
```