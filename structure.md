# Grife — project structure

This document records the layout of the grife package and its companion
executables. It describes the responsibilities of each component and how they fit
together, so that the codebase stays consistent as it grows.

The design goal: **grife is a library** that any game player implementation can
import. Interactive players (a terminal player, a future web player, ...) are
separate executables that use the library. Each executable has its `main` under
`cmd/`.

> **Terminology: `executor` vs `player`.** The **executor** is the library
> component that executes a user's command and returns its result (see below).
> The **player** is an executable file (its own `main`) that uses the library:
> it obtains the game state, runs the executor each turn, and renders the result
> in a form suitable for a human. It also decides how the state is persisted, by
> asking the serializer for GOB bytes and storing them wherever it wants (a file,
> a database, over the network).

## Directory layout

```
cmd/
  grifec/
    main.go          # the grife compiler: .grife sources -> validated GOB binary
  terminal-player/
    main.go          # the terminal player executable
model/
  ...                # structures for the in-memory state + methods/functions
parser/
  ...                # parses .grife files:   []byte forms -> State
executor/
  ...                # analyses user input (string) -> output (string)
interpreter/
  ...                # evaluates parsed grife code snippets
builtin/
  ...                # implementations of the built-in functions
serializer/
  ...                # convert a state <-> GOB (no file I/O; that is the player's job)
```

## Package responsibilities

### `cmd/`

Executables only. Every `cmd/<name>/main.go` is the entry point of one player.
**`cmd/grifec`** is the grife compiler: it validates and packs `.grife` sources
into a release GOB binary (parser → executor validation → serializer). The
initial reference player is **`cmd/terminal-player`** — a terminal-based player
included in the repository. A future web player would be another `cmd/<name>`.

### `model`

The **structures that hold the in-memory state**, plus the methods and functions
to work with them (read, inspect, mutate). This is the shared foundation that the
other components operate on.

### `parser`

Parses grife files. It accepts the raw file bytes and produces a `State`.

- `AddFile(name string, data []byte) error` — feed one file; `name` is used for
  diagnostics (file : line : col).
- `Finalize() (State, error)` — after all files are added, build the initial
  game state, including parse-time checks (e.g. diamond-inheritance rejection).
- The resulting `State` must be printable in a human-readable form.

### `executor`

Analyses a user's command and runs it. Its job is to turn user input
(`string`) into output (`string`).

- `Execute(state, cmd string) (result string, debug []string, err error)`
  — runs one command.
  - `result` — the text to show the user (e.g. what the verb's `action` returned).
  - `debug` — separate debug output that the grife code may have produced (via the
    `debug()` built-in). It is kept apart from the main result so the caller can
    route it wherever it wants. The terminal player typically prints it to
    stderr; a GUI could show it in a dedicated pane.
  - `err` — a command that could not be executed (no matching verb, ambiguous
    objects, a runtime error, ...).

### `interpreter`

Evaluates parsed grife code snippets. It takes the state and a reference to a
parsed snippet and returns the snippet's return value.
- Input: `state` + a reference to a parsed snippet.
- Output: the snippet's return value.

### `builtin`

Implementations of the **built-in functions** — those that are exported by
default and available in grife (`len`, `clone`, `get`, `set`, `keys`,
`contains`, `typeOf`, `isArray`, conversions, `debug`, `findByAncestor`, ...).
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
.grife files --(parser.AddFile / parser.Finalize)--> State
                                                          |
GOB bytes --(serializer.Unmarshal)--> State (a saved game)|
                                                          v
user input (string) --(executor.Execute(state, cmd))--> [result, debug, err]
                              |
                              v
               interpreter (state, snippet) --> return value
               builtin (backed by the same state)
                              |
                              v
              terminal-player prints result (and debug to stderr)
              terminal-player serializes state (serializer.Marshal -> GOB) and
              writes the bytes wherever it wants (file, DB, network)
```