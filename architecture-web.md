# Web player and native desktop client

Status: **decision record / draft** — the overall approach and feasibility
assessment for two new front-ends over the existing engine. No implementing code
yet; semantics and architecture only, per repo convention.

This file complements `architecture.md` (engine semantics) and
`architecture-stdlib.md` (standard-library semantics on top of the engine). It
records the **hosting** layer: how a finished `.grifegm` game is served to a
player through a browser and through a native OS window.

## 1. Scope and goals

Two front-ends over the same runtime, both giving the player the same
command-line experience `congrife` provides today, but through a GUI:

1. **Web server** (`./cmd/server`) — a game *library* served over HTTP,
   playable from a browser. Players browse the library, pick a game, and play it
   in a web terminal that mirrors `congrife`'s prompt / output / debug / error
   split.
2. **Native client** (`./cmd/grife`) — a desktop build on
   [Wails](https://github.com/wailsapp/wails) that runs the exact same game and
   the same front-end locally, without a browser.

Deliberately shared:
- a **session host** package that owns one player's game session (state,
  per-turn execution, output routing) — one implementation, two transports;
- a **front-end** (HTML/CSS/JS) that renders a game session and speaks to the
  host over a thin transport — HTTP POST in the server, the Wails runtime in the
  desktop build.

Non-goals for v1 (listed so they are not silently assumed):
- no shared/multiplayer sessions or world state;
- no autosave/reload across a server restart or a closed browser tab (session
  lives while open);
- no authoring/editing tools — the library is a read-only store of released
  games; upload of a finished `.grifegm` is supported (§4.5) but games are not
  edited here.

## 2. What already exists to build on

The engine already exposes a clean, stateless per-turn boundary that `congrife`
uses, which the web/desktop hosts can reuse verbatim:

- `serializer.Unmarshal` / `Marshal` — the `.grifegm` is a GOB-encoded
  `model.State`; a state can be (re)built from the same bytes and snapshotted
  (gob) for undo and (later) persistence.
- `executor.Validate`, `executor.OnCompile` — startup contract + derived data.
- `executor.Start` — runs `*game.on_start`, returns the welcome screen.
- `executor.ResolveVerb`, `executor.SnapshotTurn`, `executor.BeforeTurn`,
  `executor.Step`, `executor.AfterTurn` — the turn sequence.
- `executor.Result{Text, Debug, Err, Exit}` — the per-turn outcome; exactly the
  three streams the web player wants to split into frames.
- Metadata **inside the game itself**: `*game` carries `.title`, `.author`,
  `.tags` (see `stdlib/stdru/base.grife`), readable post-Unmarshal without a
  separate manifest.
- Output markup is already web-shaped: `cmd/congrife/markup.go` renders `<b>…</b>`
  and `<i>…</i>` tags; the web player can render the same tags as real HTML
  emphasis instead of ANSI colors.

The console player's loop (`cmd/congrife/main.go`, `play`) is a faithful spec
for the shared turn sequence: startup text, then per command
`BeforeTurn → Step → AfterTurn`, with debug/error routing, blank-line and
comment handling, and `Exit` terminating the session.

## 3. Shared foundation: the session host

Extract `congrife.play`'s engine-driving skeleton into a reusable package
(e.g. `sessions` or `gamehost`) that both `cmd/server` and the Wails backend
link. It owns:

- **One session = one `model.State`.** `Step` mutates the state, so every player
  gets an independent state. A new session rehydrates by re-`Unmarshal`ing the
  game's original `.grifegm` bytes (fresh and cheap) — the compiled bytes are
  the immutable seed.
- **The turn sequence** — the exact `Before/Snapshot/Step/After` + `Result`
  routing from `congrife.play`.
- **Per-session serialization of turns.** A session is touched from one place at
  a time (one HTTP handler, or one Wails call). Guard each session with a
  `sync.Mutex`; there is **no cross-session shared state**, so sessions are
  fully independent and the engine stays single-threaded per session (no
  goroutine-sharing of `State`).
- **Transport-neutral presentation**: the host yields, per turn, a small message
  bundle (submitted command, result text lines, debug lines, error line, exited
  flag, e.g. the resulting markup/state ids). The transport layer only moves
  these bundles; markup stays `<b>/<i>` tags and is rendered by the front-end.

History/undo already round-trips with the state (`model.State.History`); the host
keeps it per session for free.

- **Save/load is a host primitive, not an account feature.** The host exposes
  gob save/load of a per-session `State` (via `serializer.Marshal` /
  `serializer.Unmarshal`) as a plain capability. Nothing about accounts,
  cookies, or authentication lives here — see §8.

## 4. Web server (`./cmd/server`)

### 4.1 Layout and library discovery

- A library root is passed at startup (`-games`, default
  `/var/lib/grife/games`). It is a read-only directory of released games.
- Each game is `<name>.grifegm`; the compiler (`grifec`) writes a sibling
  metadata manifest `<name>.json` next to it carrying the release metadata:
  **title, author, extra, desc, lang, tags, version, compiled** — the 
  author-set fields plus the compiler stamp. A game without a manifest (a bare
  `.grifegm`) still lists, since those fields are also read from the state.
- At startup (and on a lightweight rescan or per-request) the server builds the
  library index. For each game the effective metadata = manifest fields **merged
  over a baseline read from the state** (`*game`), so the manifest may add or
  override (a missing/invalid one is skipped, state values kept). The merge
  overlays only non-empty manifest fields.
- **Versioning.** `*game` carries an author-set `.version` (SemVer, validated at
  compile time, e.g. `v2.15.0`) and a compiler-stamped `.compiled` (the `grifec`
  version that built the release). Both are written to the manifest and shown in
  the library table alongside the other columns.
- The index endpoint serves the rows for the library table (see §4.3).

### 4.2 Transport

The turn is a **synchronous, atomic bundle**, so plain HTTP request/response is
enough — no WebSocket push is needed:

- **Why request/response suffices.** `executor.Step` runs a whole turn and returns
  its complete `Result{Text, Debug, Err, Exit}` together. Grife code is
  synchronous and `debug()` output is collected and returned in `Result.Debug` at
  turn end, not streamed live mid-turn. There is nothing for the server to push
  while a turn is in flight, so a per-turn `POST` is a faithful, simpler transport
  and adds no dependency beyond `net/http`. WebSocket would only earn its keep for
  server-initiated notifications *outside* a turn, which v1 has none of.
- Pages and JSON are served by the built-in `net/http` (Go ≥ 1.25) with
  `html/template` for the shell and `embed`ed static assets for the front-end.
- **Session lifecycle over stateless HTTP.**
  - `POST /api/games/<name>/session` — resolve the game, `serializer.Unmarshal`
    its `.grifegm`, run `executor.Start`, register the session, and return a
    session id plus the welcome bundle.
  - `POST /api/sessions/<id>/turn` — body carries the command; the server runs one
    turn under the session's mutex and returns the output bundle as JSON.
  - Sessions are keyed by id (a hardened opaque token) and kept in memory; a
    missing/invalid id is a clear error. The front-end stores the id for the open
    game.
- Each handler binds the id → the game's original bytes → one per-session
  `model.State`. A turn is serialized per session with a `sync.Mutex`.
- **Current placement.** The session host lives in the shared package
  `internal/web` (`session.go`): the generalisation of `congrife.play`'s loop —
  `on_start`, reviewer-comment skip, per-turn `before_turn`/`Step`/`after_turn`
  aggregation, and `Exit` — into a guarded `Session` with a `SessionStore`.
  `cmd/server` is a thin HTTP adapter over it (see §3/§6 for why the host is
  shared), and `cmd/grife` drives the same host over Wails bindings.

### 4.3 Library table (index page)

- Rows carry: game name, author, tags, extra manifest info, and a Play button.
- **Sorting and filtering** are done client-side in JS over the index JSON (the
  table is small; no server-side pagination needed). Columns sortable; a text or
  per-column filter for every non-button column.
- The `<b>/<i>` markup and any untrusted text authored by game authors or
  manifest fields must be **rendered as text with the two known tags honored**,
  not arbitrary HTML, to avoid injection from game content (§5).

### 4.4 Frames in the player page

Mirror `congrife`'s own stream split so the full picture the console shows is
recoverable:
- **Main output frame** — result text (markup rendered), one message per turn,
  auto-scroll, a `> ` input at the bottom with history recall (up/down).
- **Debug frame** — `Result.Debug` lines printed as they arrive (not collapsible
  in v1; a toggle can come later).
- **Error frame** — `Result.Err` rendered below output, prefixed `[ERROR]`,
  left-ruled so it stands out in the flow.

Command history and line editing mirror the console player and live purely in the
player.js front-end:
- Up/down recall the session's past commands; the most recent is kept at the
  bottom of the stack and a short draft buffer preserves the line being typed
  before the first Up so Down returns to it. Newest entered first on Up.
- Left/right/Home/End move the caret within the line (native `input` behaviour).
- Sending a command disables the input while the `POST /turn` is in flight, so
  turns are strictly one-at-a-time; output is appended on return.
- A reviewer comment (line whose first non-space char is `>`) is shown in the
  log and never sent to the executor — the same rule as `congrife`.

Sessions are single-turn-at-a-time; a client may mark a turn as "in flight" and
ignore further input until its bundle returns.

### 4.5 Game upload

The web player can accept a finished `.grifegm` from the library page over
`POST /api/upload` (multipart field `game`), so an operator does not need shell
access to the games folder. Upload is deliberately **library-page only**: both
handed through a button and drag-and-drop; there is no upload surface on the
player page.

- **Validation before persistence.** `internal/web.ParseGame` decodes and runs the
  full validator on the raw upload bytes *before* anything is written. A file
  that is not a valid game is rejected and never touches the games folder.
- **Safe name handling.** The client file name is reduced through
  `filepath.Base`, then the stem is checked against `GameStemValid` (the same
  route-safe alphabet as `validName`: letters/digits/`-_`/non-ASCII, so `/`, `.`,
  `..` are impossible). A traversal-shaped name is neutralised to its base and
  written inside the games folder — it can never escape it.
- **Atomic, refusal to overwrite.** The bytes are written to a temp file in the
  games folder and `rename`d into place (no partially-written `.grifegm` on
  crash), and a re-upload of an existing game name returns `409 Conflict` rather
  than silently replacing a released game.
- **Bounds and transport limits.** The request body is capped with
  `http.MaxBytesReader` (64 MiB) so a hostile client cannot exhaust memory.
- **Live library.** The server keeps the index in a mutex-guarded `*library`; a
  successful upload refreshes it, so the new game appears in the table and
  `/api/games` without a restart. The GUI desktop client does **not** expose
  upload (it has a filesystem folder picker instead, §6) — this surface exists
  only where the games folder is remote.

## 5. Output safety

Result text is authored grife (operator-controlled), not end-user input, but it
is still arbitrary text from `.grifegm`/manifest content. **Whitelist rule**: only
the two standard emphasis tags are honored — `<b>…</b>` and `<i>…</i>` (rendered
in the browser as real `<strong>`/`<em>`). Everything else is escaped as plain
text. In particular **`<script>` and any other tag are forbidden**: unrecognized
tags are escaped (so they show literally) rather than executed. This is enforced
in the single shared renderer used by both the web player and the Wails webview,
so game output can never inject markup the author did not intend. Implementation
detail we must commit to: never build output via raw string concatenation that a
game could reach — sanitize once at the render boundary, both for server and
desktop.

## 6. Native client (`./cmd/grife`, Wails)

- Wails embeds a Go backend into a native window using the OS webview
  (WebKit on Linux/macOS, WebView2 on Windows) and bundles a front-end.
- Reuse the session host unchanged: the backend exposes the same turn API over
  Wails *bindings* (a JS-visible method taking a command, returning the output
  bundle). The host's turn bundle is one atomic value per turn, so bindings (and
  the same `Result{Text, Debug, Err, Exit}` split) map directly; streaming push
  via Wails *events* is possible later if server-initiated output is ever wanted,
  but v1 returns each turn's bundle from a single call.
- **Implementation shape (`cmd/grife`).** The client is a thin binding wrapper
  over the same `internal/web` core: `App` (bound as `window.go.main.App.*`)
  exposes `Library / LibraryDir / ListDir / SetLibrary / Start / Turn / End`,
  the shared player page is replaced by a
  small desktop page (`cmd/grife/frontend/`) that reuses the exact same output
  rendering and whitelist, and the shared stylesheet is served straight from
  `internal/web` via the Wails asset-server handler — so the look is one source of
  truth. No game/session logic lives in `cmd/grife`; it all lives in `internal/web`.
- **Choosing the games folder.** Wails v2 ships **no native folder dialog**, and
  we deliberately avoid a native-dialog dependency (GTK/etc.), so the library
  folder is picked with an **in-app HTML folder browser** (`ListDir(dir)` →
  subdirectories, `parent`, `SetLibrary(dir)` to switch + reload) rendered as a
  page in the desktop front-end. The folder is a player-side convenience, not a
  server setting: the CLI `-games` flag is optional and (when omitted) defaults
  the player to the **current directory**, unlike the server whose default is the
  server-side `/var/lib/grife/games`.
- **Build-tag segregation.** Wails' native build needs a system webview
  (`webkit2gtk` on Linux), which is not present on every dev/CI machine. The
  desktop entry point (`main_wails.go`, `app.go`, `assets.go`) is guarded by the
  `wails` build tag and a fallback `main` (`main.go`, `//go:build !wails`) is
  provided instead, so the default `go build ./...` and `go test ./...` stay green
  everywhere. The real GUI binary is produced on a machine with Wails' native
  deps via `build_gui_linux.sh` / `build_gui_windows.sh`, which build with
  `-tags "wails production"` — `wails` selects our entry point and `production`
  is Wails' own tag that compiles the real window (without it Wails links a stub
  that errors at runtime; `wails build` adds `production` automatically).
- Reuse the same front-end assets (the player page) as the server; the only
  difference is the transport adapter (HTTP `fetch` ↔ Wails binding call).
- This is why the transport must be a thin adapter: it is the *only* server-only
  piece.

## 7. Feasibility assessment

The project is **feasible with the current codebase and low architectural risk**;
the engine's turn boundary is already serializable and transport-agnostic. The
bulk of the work is plumbing and UI, not engine change. What is needed:

### 7.1 Required new pieces

| Need | Where | Notes |
|------|-------|-------|
| Session host package | `internal/web/session.go` | generalized from `congrife.play`; shared by the server and the Wails client via `internal/web` |
| Session registry + turn endpoint | `cmd/server` (HTTP), `cmd/grife` (Wails) | stateless HTTP / binding call over the same host; built-in `net/http` + Wails |
| Front-end (table + player) | `internal/web/assets` | shared HTML/CSS/JS; the Wails page is a thin desktop page over the same assets |
| Manifest merge + library index | `internal/web/library.go` | JSON schema for `<name>.json` |
| Wails scaffolding | `cmd/grife` | `wails` tag; requires `wails` CLI + native webview deps |

### 7.2 Environment/tooling needs

- **Go 1.26** (already in `go.mod`); nothing engine-side blocks this. The `go`
  directive is `1.26.0` to match the current `wails/v2` requirement.
- **No third-party transport dependency**: plain `net/http` suffices (see §4.2);
  the only non-stdlib deps are for Wails.
- For Wails: `wails` CLI and `wails doctor`-checked native deps —
  `webkit2gtk` on Linux, `mingw`/WebView2 on Windows, Xcode on macOS. Wails v2
  is the stable choice; v3 is in beta and should be vetted before adopting.
- Wails **cross-compilation is limited**: a desktop build must generally be
  produced on (or for) its own OS, so CI needs per-OS runners.

### 7.3 Difficulties / risks (ranked)

1. **Concurrency discipline around shared sessions.** Low engine risk because
   each session has its own `State`; the danger is only accidental global state.
   Enforce a per-session mutex and never let the interpreter run concurrently on
   one state.
2. **Session identity over stateless HTTP.** A session must be tracked across
   turns (an opaque id in the response, echoed on each command `POST`). Keep ids
   hardened/unforgeable and the session map bounded. Turn output is one atomic
   bundle, so a mid-turn split on the wire is impossible.
3. **Dependency surface.** Session/transport adds nothing to deps; the only new
   ones are Wails-specific. Watch Wails v2/v3 churn and native-toolchain coupling.
4. **Markup safety.** Whitelist `<b>/<i>` only; escape everything else and forbid
   `<script>`/unrecognized tags (§5). Single shared renderer, applied at the
   boundary for both server and desktop.
5. **Session persistence deferred.** Save/load is explicitly out of v1 (§8); a
   player who closes the tab loses the session. This is an *accepted* deferral with
   a pre-shaped seam (host gob save/load), not a gap to decide on the fly.
6. **Front-end duplication drift.** The server and desktop share one front-end;
   keeping the transport interface narrow is what prevents them diverging.
   Resisted by making the session host the single source of turn semantics.

### 7.4 Effort shape

Largest items are the shared session host + the player front-end (the library
table and Wails wrapper are comparatively small once the host exists). Reusing
`sessions` for both halves is what keeps total cost near that of a single
front-end.

## 8. Future: accounts and session resume

Later the server grows **optional accounts** and **guest sessions that resume via
a cookie, without requiring registration**. The defining constraint: none of it
may couple to — or block — the standalone native client.

- **Accounts are optional.** A visitor with no account plays as an anonymous
  guest whose open games are keyed by a cookie; resuming the same cookie restores
  them. Registration is never required to play.
- **Resume = server-side persistence (deferred, but pre-shaped).** Save/load is a
  later step; it is not implemented now, yet it must fit the existing seam — the
  host already exposes gob save/load (§3). When it lands, a playable session's
  gob bytes (`serializer.Marshal`) are persisted server-side in **separate
  folders per user / long-lived session** (e.g. a per-account or per-session save
  directory), so a returning player — same cookie/account — is handed that stored
  state and open games and undo history resume across a tab close, a browser
  restart, even a server restart. Whether a *save file name* is introduced (so one
  user can keep several save points) is **undecided and deferred** — a single
  implicit "continue" slot per user/session is fine for now, and naming can be
  added later without disturbing the shape.
- **The cookie carries only a server-side reference** (a token that indexes the
  stored session), never the game state itself. State live in server memory /
  storage, not on the client.
- **Invariant — auth stays in the HTTP layer.** Accounts, authentication, cookies
  and session persistence live *exclusively* in `cmd/server`'s HTTP layer. The
  shared `sessions` host remains account-free and transport-agnostic: it owns
  "one game, one `State`, per-turn execution" and exposes gob save/load (§3), and
  nothing more. The Wails desktop client drives the host with a single implicit
  local session and zero authentication, so adding accounts/cookies on the server
  can never change or disturb the native client.

## 9. Open questions

- **Save/reload**: explicitly deferred — not implemented now. When it lands it
  reuses the host's gob save/load (§3) with server-side folders per user /
  long-lived session (§8). Open sub-question: introduce a *save file name* for
  several save points per user, or keep a single implicit "continue" slot?
- **Library growth**: do we need hot-reload of the library (rescan on a signal /
  on file mtime) or is startup-load enough?
- **Wails version**: v2 (stable) vs v3 (beta) for `cmd/grife`.
- **Session identity**: opaque in-memory token vs a short-lived signed cookie, and
  a session idle/eviction policy.
- **Markup scope**: keep `<b>/<i>` only, or extend the markup set shared by the
  console and web renderers.

## 10. Front-end language (i18n)

The two graphical front-ends (web player and desktop client) are localizable. The
system is deliberately extensible: **adding a language is adding one JSON file,
with no Go changes**.

- **Catalog lives in `i18n/`** at the repo root. It is itself a Go package that
  embeds its own `*.json` files and exposes `All() Catalog` — the available
  languages (code + native name), the default, and a dictionary per language.
  `en.json` is the **baseline**; every other language only overrides the keys it
  translates, and missing keys fall back to English (so a partially translated
  language still renders, and newly added English strings appear everywhere).
  Nested plural maps merge per-category.
- **Translation is client-side.** The Go side just ships the catalog; the
  browser/WebView performs the actual translation from a shared helper
  (`internal/web/assets/i18n.js`) that all front-ends load. Elements are tagged
  with `data-i18n="key"` (text) / `data-i18n-attr="placeholder:key;..."` /
  `data-count=n` (for plurals); dynamic strings call `I18n.t("key", {msg: …})`.
  Plural selection uses the browser's `Intl.PluralRules`, so a language's plural
  categories (`one`/`few`/`many`/`other`) need no Go-side rules.
- **Language state** is kept in `localStorage` (key `grife.lang`), defaulting to
  the catalog default; the chosen language is applied to `<html lang>` and the
  visible text, and switching is instant (no reload) via a `<select>` in the
  header.
- **Transports** contract: the web server serves the catalog at
  `/api/i18n.json` and the helper at `/i18n.js`; the desktop client gets the same
  catalog from the `App.I18nCatalog` binding and loads `/assets/i18n.js` through
  its asset server. Both store the selection in the same localStorage key, so the
  look and language are consistent across a window and a browser.
- **Scope**: library page labels and empty/error text, the player page's command
  placeholder/hint and per-turn status strings, and the desktop folder picker.

## 11. Theme switching (dark / light)

The two front-ends support switching the whole look between a **dark** (default)
and a **light** theme, with a `<select>` next to the language one.

- **Themes are pure CSS variables.** `style.css` declares the full set of
  variables on `:root` (dark) and re-declares the same variables under
  `:root[data-theme="light"]`. Every rule uses the variables, so no per-theme
  rules are needed; the theme is toggled by setting `data-theme` on `<html>`.
  Hard-coded colours that can't be expressed variably (row hover, selector arrow
  and focus ring) are also tokenised as variables for both themes.
- **Client-side switch.** A shared helper `internal/web/assets/theme.js` keeps the
  choice in `localStorage` (key `grife.theme`: `"dark"` | `"light"`), applies it
  to `<html>` before paint, and wires the `<select>`. Switching is instant (no
  reload) and the label options are translated via `I18n.t` (`theme.dark` /
  `theme.light`). Default is dark; light is adopted only on explicit choice.
- **Transports** contract mirrors i18n: the server serves the helper at
  `/theme.js`; the desktop client loads `/assets/theme.js` through its asset
  server. Both read/write the same localStorage key, so the chosen theme matches
  across a window and a browser.