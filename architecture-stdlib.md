# Grife — architecture of the standard library

This document records the chosen design decisions for the **standard library**
(`stdlib/`) — the grife-defined game mechanics that run on top of the engine.
It complements `architecture.md`, which records the engine's own architecture
(the language, parser, interpreter, executor, serializer). The split is
deliberate:

- `architecture.md` — the **engine**: the data/code model, the parser and AST,
  the interpreter, the built-in namespace, the executor, serialization. What the
  engine itself knows and does.
- `architecture-stdlib.md` — the **standard library**: the base game objects
  (`*game`, `verb`, `room`), the verb/command model, and grammatical
  morphology (cases). What is expressed **in grife**, as data and `=>`
  functions, on top of the interpreter.

The driving principle is the same everywhere: the engine stays small, generic
and free of hard-coded game rules; mechanics live in stdlib grife as data that
the executor and the interpreter interpret. Decisions only, no code.

As in `architecture.md`, identifiers and technical prose are in English.
Russian words appear **only inside string literal values in examples**, because
they illustrate real game content (verb names, case forms).

---

## 1. The standard library's role

The stdlib defines the base game objects and the conventions the executor relies
on. It ships as a set of grife files in the `stdlib/stdru/` directory (base,
classes, roles, verbs), compiled together with the author's game file. A game
author may either compile the stdlib alongside their own file or copy and edit
it.

**The preferred way to change the stdlib is the `!` override operator** (see
`architecture.md` §3): a game redefines an existing stdlib object (`!room:` to
rebuild it) or a single field (`!take.do:` to replace a verb's `do`, with
`super()` re-dispatching to the original) without editing the stdlib sources.
This keeps the game's own stdlib version separate from the library, so the
library can be upgraded and the game's overrides still apply — there is no need
to copy `stdlib/stdru` into the game.

An id with a leading `*` (`*game`, `*player`) name a **singleton base** — a
service object a game inherits exactly once, the inheritor named after the base
without its `*` (e.g. `game: *game`, `player: *player`). The compiler enforces
exactly one *direct* inheritor with the expected name. Because `*` is not a valid
identifier character in the code layer, a singleton base is **not addressable
from code** — it exists solely for inheritance; the code always references the
inheritor (`player.location`). Other service objects (the `verb` base, the
roles) are ordinary, non-reserved names.

The stdlib provides:

- `*game` — the gameplay object: metadata + lifecycle hooks (see §4).
- `verb` — the prototype (base object) every verb inherits (see §6).
- `room` — the base room object.
- Compass direction verbs built on `go` (see §6.3).
- Helper/rendering functions (`describe`, `move_player`) and the `player`
  contract (see §3).

---

## 2. The world model in stdlib

The world is described as ordinary grife objects. Nothing is predefined by the
engine; `room`, `item`, `container`, and the vocabulary of classes are just
objects the author writes in grife and inherits as needed.

The minimal world contract the executor requires:

- **`player`** — the eyes through which the world is seen and the actor. Its
  `location` field points at the current room. The executor reads
  `player.location` when an action needs a room reference; it does **not**
  interpret `location` magically — it is an ordinary player↔room link.
- **`*game` inheritor** — exactly one object inheriting `*game`; carries the
  metadata and lifecycle hooks (§4).

Conventions for moving between rooms:

- A room links to its neighbours through fields conventionally named by a
  direction: `.n`, `.s`, `.e`, `.w` (or `.nw`, `.se`, …). Example:

  ```grife
  kitchen: room
  .e: @cellar
  ```

  `cellar: room`
  ```grife
  .w: @kitchen
  ```

- `location` is not magic: on entering a room the script reassigns
  `player.location` and renders the new room's title/description.
- Compass words (see §6.3) map to the `go` verb, which resolves the direction
  field of the current room and moves the player.

---

## 3. The `player` contract

The script must declare the player **inheritor** (named `player`, inheriting the
`*player` singleton base) and set `.location` to the starting room:

```grife
*player:
player: *player
.location: @kitchen
```

The stdlib ships the `*player` singleton base; the author names its single
inheritor `player` and fills in a real starting room. The executor's
start/release validation (also run by the compiler) requires that
`player.location` name an existing room.

---

## 4. Lifecycle hooks on `*game`

The engine recognizes a fixed set of **hook** fields on the `*game` inheritor.
Each is evaluated like a verb's `do` (a `=>` function, or a plain string rendered
to text). The stdlib declares defaults on the base `*game`; a game inherits it
and overrides what it needs.

- `on_start` — runs once during startup, before the first turn. Single point of
  startup output composition.
- `before_turn` — runs before each real (non-blank) turn, once the line's verb is
  known. Receives the resolved `verb` (or `none`).
- `after_turn` — runs after each real turn. Receives the resolved `verb`; the
  default body increments `.turn` unless the verb is `.fast`.
- `unknown_verb` — called when the command's first word matches no `verb`;
  receives the unresolved word bound to a single `name` parameter.
- `unknown_noun` — called when a subject names no object; receives the word as
  `name`.
- `bad_noun_role` — called when a subject names a known object that fits no
  role's `.of` class in the command (the object exists, but no slot accepts it);
  receives the word as `name`. See §8.

Hooks resolve fields against the **inheritor**, never the base `*game`, so an
override takes effect and a relative read like `.title` returns the inheritor's
value. This is what lets `after_turn`'s `.turn++` mutate the gameplay object, not
the stdlib base:

```grife
game: *game
.after_turn: verb => { debug("Конец хода {.turn}"); super() }
```

`super()` re-dispatches the base hook's body (see `architecture.md` §7).

Signal example for a hook body (from `stdru.grife`):

```grife
.unknown_verb: name => { "Не понимаю глагол { name }, попробуйте переформулировать." }
.unknown_noun: name => { "Не вижу здесь { name }." }
```

A missing `*game`/inheritor or missing hook is a silent no-op; a hook that
yields `none` produces no output text. Without a `*game`, the executor falls
back to a generic English error.

### 4.1 Game-over handling

The `*game` base carries three cooperating fields that model a terminal game
state:

```grife
.ended: false
.end: success => { .ended = true; "{success ? 'Вы выиграли!' : 'Вы проиграли...'}" }
.end_error: "Игра уже окончена."
```

- `.ended` — a `bool` flag, flipped to `true` when the game reaches a terminal
  state. The author typically flips it by calling the `.end` hook.
- `.end(success)` — the hook a verb (usually through the game's own code) calls
  to finish the game. It sets `.ended = true` and returns a win/lose message
  depending on `success`. It is an ordinary hook, not a reserved verb.
- `.end_error` — the message shown for any command attempted once the game has
  ended.

**Executor guard.** While `.ended == true`, the executor answers **every**
command — a known verb and an unknown word alike — with the `.end_error` text,
with a single exception: verbs whose object carries `game_end: true` **or**
`past_end: true`. These are **opt-in flags** the game author sets on commands
that may still run once the game has ended; the stdlib's `exit` verb sets
`game_end: true` so the player can always quit, and its `undoes` verb sets
`past_end: true` so the player can still roll back the final turn after the game
is over (`past_end` is the same opt-in as `game_end`, provided so a live-session
bookkeeping command does not have to read as if it "reaches the end"). They are
plain fields read from the resolved verb, not hardcoded names, so an author can
allow any command after the game is over by tagging its verb with
`game_end: true`/`past_end: true`. No hook (`unknown_verb`, `unknown_noun`,
`before_turn`, `after_turn`) runs for a blocked command, and a blocked command
has no side effects. The guarded message is produced by the executor itself and
is not run through the verb system. Additionally, while the game has ended the
`before_turn` and `after_turn` lifecycle hooks are **never invoked** (`BeforeTurn`/
`AfterTurn` in the executor short-circuit to a no-op), so no `.turn` increment
or side effect runs once the game is over.

An absent `*game`/`.ended`, or a non-`true` `.ended`, disables the guard
entirely. A verb with neither `game_end` nor `past_end` (or with the fields set
to falsy values) is blocked once the game has ended.

### 4.2 Release metadata and versioning on `*game`

The `*game` inheritor carries the release metadata that the compiler stamps into
the shipped game and its manifest (`grifec`), and that a game library shows in
its index (see `architecture-web.md` §4.1). These are ordinary plain fields,
resolved against the inheritor like the hooks above:

```grife
.title: Неизвестная игра
.author: Неизвестный автор
.desc: Описание игры
.lang: unknown
.tags: []
.version: v0.0.1
```

- `.version` — the **author-set** release version, a Semantic Version
  (`MAJOR.MINOR.PATCH`, with optional `v` prefix and `-prerelease`/`+build`
  suffixes; e.g. `v2.15.0`). **`grifec` validates the resolved `.version` at
  compile time and rejects an invalid value**, so a badly-versioned game never
  ships.
- `.compiled` — the **compiler stamp**: `grifec` sets `.compiled` to its own
  build version (`main.version`, "dev" for ad-hoc builds) on the inheritor before
  serialization. It is not author-set; it records which compiler produced the
  release. It stays plain data, so it reads back from the state and the manifest
  like any other field.
- The engine does not interpret `.version`/`.compiled`; they are data consumed by
  the compiler (validation/stamping) and by library/UI layers. `.title`/
  `.author`/`.extra`/`.desc`/`.lang`/`.tags` likewise carry no engine behavior
  beyond being strings/arrays readable via `state.Lookup`.

---

## 5. Data-authoring conventions

Several fields in this document are "list-like": they may hold **a single value,
an array, `none`, or be absent**. This uniformity is a core stdlib convention.
The executor always reads such fields **as a list**, normalizing at the boundary
(`listRefs`/`listStrings` in `executor/roles.go`):

```
none  (field absent or explicitly `none`)  -> []        (empty list)
array                                       -> the array
single value                                -> [the value]
```

Wherever this document says a field "may be a single value or an array", that
field is read as a list: a single value is wrapped in a one-element list, an
array passes through, and absent/`none` becomes an empty list. This is how
`.syn: иди` and `.syn: [иди, пойти]` both work while the executor always sees a
list. Absent is expressed as `none` and is falsy, so `if not .opened` in grife
detects it naturally.

The list-like fields of the stdlib are `.syn`, `.template`, `.roles`,
`.names`, and `.name_format`.

All external-facing identifiers in the stdlib — object ids, field names, and the
built-in names they use (`type_of`, `decline_ru`) — follow
`snake_case` (see the naming convention in `architecture.md` §2). So the
lifecycle-hook fields are written `on_start`, `before_turn`, `after_turn`,
`unknown_verb`, `unknown_noun`, and the argument roles are `role_what`,
`look_around`, `move_player`, etc.

---

## 6. Verbs: the command model

### 6.1 The current minimal model (implemented)

A **verb is an object inheriting `verb`**. The executor performs a minimal
parse per command:

1. **Whitespace compaction** — the line is split into words; the first word is the
   verb, the rest are its arguments.
2. **Verb resolution** — the first word is looked up among all objects inheriting
   (transitively) from `verb`, matched by the verb's `name` or any of its
   `syn` synonyms.
3. **Subject resolution** — each remaining word is looked up among all objects by
   `name` (no conjunctions, cases or prepositions yet).
4. **Invoke `do`** — the verb's `do` function is called with the subject objects
   as positional arguments; its returned string is the result text. If it calls
   the `exit` builtin, the result carries an exit request and the player stops.

The verb carries its metadata as ordinary fields:

```grife
verb:
.do: "This verb is not implemented"
.fast: false
```

```grife
go: verb
.name: идти
.syn: [иди, пойти]
.do: dir => { ... }
```

- `.name` — the primary spelling the player uses to address the verb.
- `.syn` — alternative spellings: a single value or an array; each value is a
  string, or a reference to a helper object whose `name` is the alias (used when
  the alias must be declinable and therefore cannot be a bare string).

  **Resolution priority: a `syn` match wins over a `name` match.** When the user
  types a word that is both some object's `name` and (through a `syn`, including a
  `syn` reference) another object's alias, the object owning the `syn` resolves.
  This makes a declinable helper word referenced by `.syn: @mouth` effectively
  non-addressable by its own name: "рот"/"рта" (the helper's `name`/`name_rod`)
  address the **owner** of the synonym (the object whose `.syn: @mouth`), whose
  case forms then apply, not the helper itself (see §7's object lookup and §8's
  `resolveObject`).
- `.do` — the action. It is **not** lazy (an explicit `=>` function), so it may
  mutate the state.
- `.fast` — a hint: the verb does not consume a turn, so `after_turn` skips
  `.turn++`.

### 6.2 Direction verbs and the bare `.`

Compass direction words are ordinary `verb` objects whose `do` hands **itself**
to the `go` verb via the bare dot:

```grife
north: verb
.name: север
.syn: с
.do: => { go.do(.) }
.field: n
```

Here `.` is the object itself in whose field the snippet is declared (the
`north` verb); it is passed to `go.do(.)` so the movement verb can read
`.field` (`n`). The executor short-circuits a bare compass word straight to the
`go` verb; the author still writes `go` by hand. Direction spellings and their
aliases (`n`/`север`, `с`/`север`, …) live in the direction-verb data.

### 6.3 The composed movement verb

`go` reads the direction field off the current room and moves the player:

```grife
go: verb
.name: идти
.syn: [иди, пойти]
.do: dir => {
    if not dir.field { return "Нет такого направления." }
    curLoc: player.location
    if not curLoc { return "Твоё местоположение неизвестно." }
    target: curLoc[dir.field]
    if not target { return "Нет выхода в этом направлении." }
    move_player(target)
}
```

---

## 7. Cases (grammatical morphology)

### 7.1 Case codes

Russian has six grammatical cases. The engine recognizes them by short **case
codes** — the same suffixes used in the `_case` field names:

| Code | Case            | Example (nom. key/ключ → form) |
|------|-----------------|--------------------------------|
| `im` | nominative      | `ключ`                         |
| `rod`| genitive        | `ключа`                        |
| `dat`| dative          | `ключу`                        |
| `vin`| accusative      | `ключ`                         |
| `tv` | instrumental    | `ключом`                       |
| `pr` | prepositional   | `ключе`                        |

### 7.2 Case forms of names (`name`, `name_*`)

An object has a `name` by which the user addresses it. **`name` itself is the
nominative** — there is **no `name_im` field**; `name` *is* case `im`. For the
other cases each declinable word provides its forms as ordinary fields with the
`_case` suffix:

```
.name → .name_rod, .name_dat, .name_vin, .name_tv, .name_pr
```

Example:

```grife
silverKey: item
.name: ключ          # nominative; no name_im
.name_rod: ключа
.name_dat: ключу
.name_vin: ключ
.name_tv: ключом
.name_pr: ключе
```

### 7.3 Words as objects; an item's `.name_format`

A full name is an ordered list of **word tokens**. Each token is a separate grife
object (typically of class `word`) holding its own `.name` (the single token) and
the morphology it needs. An item declares its words in display order in
**`.name_format`** — an array of object references, structurally the noun analogue
of the verb's `.template` (deliberately named `.name_format`, not `.template`, so
the two never collide). The **head noun is the item itself** and must appear in
`.name_format` where it belongs: it may be referenced by its own id (`[ @silver,
@key ]`) or, more tersely, **by a bare `.`** — a self-reference to the object in
whose field the value is declared (`.name_format: @gray, .`). The `.` is parsed
as a reference to the declaring object, exactly as if written by id.

A `word` object referenced by some item's `.name_format` (other than that item
itself) is purely a lexeme: it is **not addressable by its own name**. "серый"
names `wolf`'s descriptor, not an object the player can point at, so the executor
does not resolve it (see §8.2, `resolveObject`). The head noun's self-reference —
whether `.` or its own id — keeps that item addressable.

A `word` object carries:
- `.name` — the token text. **Always a single token: no spaces.** (A token is the
  smallest unit the command parser can match, so "чистого золота" cannot be one
  word — it is two words `чистого`, `золота`.)
- `.gender` — `"m"`/`"f"`/`"n"`, used to decline the word (§7.6).
- `.anima` — boolean, marks an **animate** entity; defaults to falsy. Consulted
  only for the accusative of a masculine word: animate men decline it as the
  genitive (волк→волка, серый→серого), inanimate ones keep the nominative
  (§7.6). Set on both the item and any of its descriptor words so the whole
  phrase declines ("серого волка", not "серый волк").
- `.fixed_case` — defaults to falsy (the word **declines**). When `true`, the word
  is **non-declinable** and is rendered verbatim in every case; `on_compile`
  leaves it alone.

Examples:

```grife
silver: word
.name: серебрянный
.gender: m

key: item
.name: ключ
.name_format: [@silver, @key]    # "серебрянный ключ"
```

Fixed attributes are non-declinable words holding their final form:

```grife
of_giant: word
.name: великана
.fixed_case: true                 # rendered verbatim: "ключа великана"

clean: word
.name: чистого
.fixed_case: true

gold: word
.name: золота
.fixed_case: true

richKey: item
.name: ключ
.name_format: [@clean, @gold, @richKey]  # "ключ чистого золота" (two fixed words)
```

A bare noun needs no `.name_format`; when it is absent, the name is just the
item's own `.name` (§7.5).

### 7.4 (was the `name_format` string) — removed

The first design declared word order via a plain-string `name_format` with a `!`
marker. It is **removed**. Word order now falls out of the **`.name_format`
array** of references (the object list), and declinable-vs-fixed is a per-word
`.fixed_case` flag. There is no template string to parse.

### 7.5 Rendering: obj.rn(case) reads ready forms

`rn` renders the full name of an object in a given case. It is a **method on the
`named` base class, written in grife in stdru** — *not* a Go built-in — so a
non-Russian game can substitute a different inflector per language without
touching the engine: the whole *scheme* (which fields, `.name_format`
traversal, ordering) lives in grife, and `rn` delegates *nothing* to
`decline_ru`. It reads only the case forms that already exist as `name_*` fields
on each word.

Signature `obj.rn(case)`. It:

1. walks `words = arr(obj.name_format)` (the ordered word list); a bare noun has
   none, and is treated as a one-word phrase of the noun itself, so it still
   renders through the selected case form below;
2. for each word slot, if `word.fixed_case == true`, or `case` is `im`
   (nominative, so the base `name` is used), renders `word.name` verbatim;
3. otherwise reads the ready form `word["name_" + case]` — which `on_compile`
   pre-filled (or the author hand-wrote) — and uses it;
4. joins the kept tokens with a single space.

`rn` never declines a word itself. The `name_*` fields were filled by the
`*game.on_compile` hook (§7.6), or written by hand to override an exception.

Examples, case `rod`:

- `key.rn("rod")` → "ключа" (no `.name_format`)
- `silverKey.rn("rod")` → "серебрянного ключа"
- `richKey.rn("rod")` → "ключа чистого золота"
- `resnoyKey.rn("rod")` → "резного ключа великана"

A plain phrase can still be assembled by hand when the sentence needs one fixed
form — e.g. via the item's own `name_rod`:

```
"Здесь нет {.name_rod}"
```

The grife script chooses which case to render depending on the sentence.

### 7.6 Generation stays in the engine; `on_compile` fills the fields

- **Russian morphology generation is a single Go built-in in the engine**:
  `decline_ru`. It stays in Go because full Russian morphology is far too complex
  to reimplement in the mini language, and a hand-tuned Go function is the only
  sane way to get it right.
- **Its signature is `decline_ru(word: string, case: code, gender: gender,
  anima: bool) -> string`.** `word` is a **single token** (a `word` object's
  `.name`, or an item's `.name`). `case` is one of the software case codes
  `rod`/`dat`/`vin`/`tv`/`pr`; the nominative is `word` itself (there is no
  `.name_im`, §7.2), so declination never re-derives the nominative. `gender` is
  `"m"`/`"f"`/`"n"` (or `none` to guess) — the gender of the word, needed for
  correct noun and gender-agreeing adjective declension; it comes from the
  object's `.gender` field, or is guessed from the ending when absent/`none`.
  `.gender` may be omitted: the part of speech (adjective vs noun) and, for a
  noun lacking an explicit gender, the gender are guessed from the ending (see
  below). `anima` is a boolean marking an **animate** entity (default false),
  needed only for the accusative of a masculine word: an animate masculine
  noun/adjective takes the **genitive** form in the accusative (волк→волка,
  серый→серого), while an inanimate one keeps the nominative (стол→стол). The
  result is the inflected form, a single string.
- **The part of speech and gender are guessed from the ending** when not given
  explicitly. A word ending in an adjective suffix (`-ый/-ий/-ой`, `-ая/-яя`,
  `-ое/-ее`) declines as an adjective; anything else declines as a noun. A noun's
  gender is taken from `.gender` when present, else guessed: `-а/-я` → feminine,
  `-о/-е` → neuter, hard consonant → masculine, `-ь` → feminine by default
  (ambiguous; pass `.gender` to override). The inflection is **ending-driven** and
  pragmatic, not a full morphological analyser — an unusual word (e.g. a `-ий`
  noun like `гений`) may be mis-split. The author overrides any such exception by
  hand-writing a `name_*` form (§7.6).
- **`decline_ru` is the only thing that generates forms, and it runs at compile
  time.** `rn` (§7.5) and any manual script only *read* the ready `name_*` fields
  — they never call `decline_ru`.
- A **post-parse pass** fills in the missing forms: after all objects are parsed,
  grifec runs the `*game.on_compile` hook, which walks every declinable word
  (items and `word` objects whose `fixed_case` is falsy) and populates the missing
  `name_rod … name_pr` case fields — only where the author did not define them
  explicitly — using `decline_ru(word, case, word.gender, word.anima)`. `fixed_case: true`
  words are skipped. Because this runs before the state is serialized, the filled
  forms are baked into the released game. Because it fills *only* what is missing,
  the author can hand-write any single form to override `decline_ru` on exceptions.
  Each `name_*` is a single string, like `name` itself.
- **The rendering method `rn` is grife `obj.rn(case)` on `named` in stdru**
  (§7.5), not a Go built-in. It reads ready `name_*` fields; the *scheme*
  (`.name_format` traversal, `.fixed_case` handling, ordering) is stdlib grife.
  This lets an author override the scheme or support another language (typically
  by redefining `rn` on the `named` base) on top of the same mechanism.
- The **executor** looks up an object mentioned by the user not only via `name`
  but also via the `name_*` forms, so the player can address an object in any
  case ("возьми ключа" from the genitive still resolves the key).

---

## 8. The designed verb/template model (roles)

> **Status.** The executor already interprets a verb's `.template`/roles: the
> stdlib's verb data lives in grife and is parsed generically, with nothing
> hard-coded in the engine. Still designed-but-not-implemented within the model
> below are the parts marked as future: case-based disambiguation among multiple
> bare roles (§8.6 pt. 4) and the case-driven correction phrasing at the end of
> §8.6 (the current executor echoes a simpler, marker-based correction, see
> §8.6). The full description lives in the verb's data, and the executor stays a
> small, generic interpreter of that data.

### 8.1 Design axioms

- The **verb always comes first** in a command.
- The order of the **arguments is free**: "положить стакан на стол" and
  "положить на стол стакан" bind identically.
- **Cases are not used to parse** commands (except the one disambiguation in
  §8.6). Cases are used only to **generate grammatically correct phrases**.
- **Prepositions** (and, more generally, role markers) identify an argument's
  **role**. The class of the object (`of`) further constrains which objects fit a
  role.

### 8.2 A role

The verb's argument structure is described by **roles**. A **role** describes a
**slot** in the verb's syntax template — one argument of the verb. A role is a
named grife object referenced from `.template` (and possibly from other roles'
`.roles`); its id is just a name by which it is referenced.

A role object referenced by some verb's `.template` is structural scaffolding,
**not an addressable noun**: even if it happens to carry a `.name`, the executor
does not resolve it from player input (see `resolveObject`, §8 resolution). Roles
are addressed only by the engine when laying out the template.

In the common case a role has a single, unambiguous way to be expressed. Its
fields are:

- `.names` — the marker: the exact sequence of words that introduces the
  argument. A **single string** or an **array of strings**; multi-word markers
  are natural array elements (`[с, помощью]`, `[при, помощи]`). **Absent or
  `none` means a bare argument** — no marker, the argument is the first
  unmatched word (e.g. "молотком", "гвоздь") — read as a single string or an array
  (§5).
- `.case` — the case code that the argument's noun should be rendered in when
  building a phrase (see §7). This is the field that drives `rn`.
- `.of` — optional. The name (a bare string, **not** a reference) of a parent
  class an object must inherit for it to fit this role. Absent = any object
  fits. This is how "на" only takes a `surface`, "в" only a `container`.

```grife
# Bare role: no marker. `.names` is absent → a bare (0-element) marker.
what:
.case: vin

# Marked role: marker "на", objects must inherit surface.
into_surface:
.names: на
.case: vin
.of: surface
```

### 8.3 Combined roles (`.roles`)

When a role can be expressed in several different ways (several markers /
prepositions or frames), it is a **combined role** carrying `.roles` — a list of
references (a single ref or an array; §5) to other roles, each a **leaf** with its own
`.names`/`.case`/`.of`. The combined role is still **one slot and one `do`
parameter**; its `.roles` are merely the alternative ways the player may express
that slot.

```grife
on_surface:
.names: на
.case: vin
.of: surface

in_container:
.names: в
.case: vin
.of: container

onto:              # one slot, several ways to express it
.roles: [@on_surface, @in_container]
```

A role is either a **leaf** (has `.names`/`.case`/`.of`) or a **combined** (has
`.roles`). Deeper nesting is not needed in practice; the executor is free to
accept or reject recursion.

Leaves are the unit of reuse: the same leaf role may be referenced from several
combined roles and several verbs. Two needs are met by the same data — e.g.
`on_surface`/`in_container` are shared by `place`, and `in_container` alone is
also enough for a narrower `into` role (see §8.7).

### 8.4 The verb template and `do` binding

A verb lists its roles in `.template` — a single reference or an array (§5). Each
element is a role reference (leaf, like `what`, or combined,
like `into`):

```grife
hammer: verb
.name: забить
.template: [@what, @into, @with]
.do: what, into, with => { ... }
```

Binding rules:

- The roles of `.template` are passed to `do` **by position**: the first
  `.template` role is `do`'s first argument, the second is the second, and so
  on. The executor parses the player's arguments (order-free), then lays them
  out in `.template` order for the positional call.
- **The `do` parameter names are author hints, not matched to role ids.** The
  interpreter binds parameters positionally (`arg[i]` → the `i`-th declared
  name), so the author may name them freely (`do: what, onto => ...`); whatever
  they are called, they receive the roles in `.template` order. A combined
  role's `.roles` are representations of one slot and do **not** get their own
  parameters.
- A **rule/constraint**: `len(.template)` must equal the number of `do`
  parameters (the interpreter enforces "too many arguments"), and the order
  matches.

### 8.5 Missing roles

Every role in `.template` may be omitted by the player. The executor does **not**
hard-code a "role missed" diagnostic: a missing role is materialized as a `none`
argument and passed to `do`, so the verb itself phrases the "чего/куда" message
(e.g. `go` answers "Куда ты хочешь пойти?").

Because `do` binds positionally, an omitted role **in the middle** must be
materialized as an explicit `none` argument so later roles do not shift. The
`evaluate` path already turns trailing missing parameters into `none`
(see `architecture.md`); the executor fills the interior gaps to keep positional
alignment. Inside the `do` body, a missing role reads as `none` and is falsy:

```grife
.do: what, into, with => {
    if not into { "Куда забить?" }
    ...
}
```

### 8.6 How the executor parses a command

The executor is a **generic interpreter of the verb's data**, with nothing about
specific verbs, prepositions or classes hard-coded:

1. Take the tokens after the verb (the verb is first — axiom §8.1).
2. Treat the arguments as a **bag** (order-free).
3. For each token run, try to match a **role**: if the role is combined, expand
   it into its leaf `.roles`; if a leaf's marker sequence matches the forthcoming
   tokens, the slot is filled, and (if `.of` is set) the object must inherit the
   named class.
4. A **bare** role (empty marker) matches a token with no marker. If, within a
   single verb, there is more than one bare role, the case code disambiguates by
   declining the candidate (e.g. "гвоздь" → `vin` → `what`; "молотком" → `tv` →
   `with`). This is the single deliberate exception to "cases are not used to
   parse", and it applies **only** among bare roles.
5. Lay the found arguments out in `.template` order as the positional arguments
   of the `do` call (the `do` parameter names are just author hints), filling
   missing roles with `none` (§8.5).

**Explicit markers win over inferred ones.** Within one verb a combined role's
leaves are tried for a written-out marker first, across *all* leaves, before any
leaf is allowed to fill the slot by *inferring* its own marker from a bare token.
So in a combined `onto` role of `on_surface` ("на") + `in_surface` ("в"),
"положить козу в лодку" fills with the `в` leaf and consumes the "в"; the `на`
leaf's inferred fallback must not swallow the boat first and leave the written-out
"в" stranded as an unmatched noun.

**Multiword object names.** A role's object is matched by a **single word** by
default, but a marked (and bare) role also matches an object's full
`.name_format` **phrase** — two or more consecutive tokens (e.g. `maw` with
`name_format: . @of_wolf` is addressed as "пасть волка", so "положить палец в
пасть волка" resolves `maw` and consumes both words). Each phrase part is
matched like a lone object (`name` plus the `name_*` case forms, or a `syn`
synonym — so "пасть" is also addressable as its synonym "рот" inside the
phrase); the head noun self-reference (`.`) contributes the object's own name. A multiword phrase is
preferred over a single word and is matched greedily among candidate objects.
Only the *owner* of a `name_format` phrase must be addressable; the helper words
it references (e.g. `of_wolf`) remain non-addressable lexemes and are not
openable on their own even though they participate in the phrase. The shorter
"в пасть" (just the head noun) keeps working.

**Forgotten-marker echo.** A marked role may be filled by a bare token that
satisfies the role's `.of` class even when its marker is absent — the author
"forgot" the preposition. In that case the executor reconstructs the command it
understood and echoes it **in parentheses as the first printed line**, before the
game's own output:
`(идти на восток)` for input "идти восток". When every marker was written out
explicitly ("идти на восток"), no echo is produced. Roles that resolve to no
object at all are left unmatched and reported via the `unknown_noun` hook; a
token that names a **known** object which fits no role's class (the object
exists, but no slot accepts it — e.g. "положить палец в небо", where `небо` is
a `distant`, not a surface/container) is reported via the `bad_noun_role` hook
instead, so the game can answer "known but unusable here" rather than "unknown".
When reporting an unmatched token, a role
**marker** (a preposition such as "в"/"на"/"из") is never the subject named by
the player — so if a marker was followed by an unresolvable noun, the reply
names that noun, not the marker: `положить палец в коробку` reports it does not
know "коробку", not "в".

Correction falls out of the data itself: a slot whose role has a marker but no
matching input (e.g. a second bare argument that a marked `onto` role expects) is
rephrased by the executor using the role's `.case` — the data knows "this slot
wants a marker + a class", so "положить стакан стол" can be offered as
"положить стакан **на** стол". *(This case-driven phrasing is the designed,
richer form; the currently-implemented executor echoes the simpler
marker-based correction described above.)*

### 8.7 Expressive examples

A shared set of leaves serves both verbs. `what` is a bare role two verbs share;
`on_surface` and `in_container` are marked leaves reused across combined roles.

```grife
surface:
container:
tool:

# Bare role, shared by both verbs.
what:
.case: vin                       # no `.names`, no `.of`

# Marked leaves, reused by both verbs below.
on_surface:
.names: на
.case: vin
.of: surface

in_container:
.names: в
.case: vin
.of: container
```

**"Забить гвоздь в стол с помощью молотка"** — the designated hard case of two
object-arguments. It works *without* case-based disambiguation because the
instrument is carried by an explicit multi-word marker:

```grife
with_bare:
.case: tv                        # "молотком" — bare instrumental

with_help:
.names: [с, помощью]
.case: rod
.of: tool

into:                            # slot "куда": a narrower subset of `onto`
.roles: [@in_container]

with:                            # slot "чем": bare OR "с помощью"
.roles: [@with_bare, @with_help]

hammer: verb
.name: забить
.template: [@what, @into, @with]
.do: what, into, with => { ... }
```

- "забить гвоздь в стол с помощью молотка" → `what=гвоздь`, `into=стол`
  (marker `в`), `with=молотка` (marker `[с, помощь]`) — one bare argument, no
  declension needed for parsing.
- "забить гвоздь молотком" → two bare arguments (`гвоздь` bare-`what`-`vin`,
  `молотком` bare-`with`-`tv`); disambiguated by case among the two bare roles.
- "забить гвоздь на стол" → rejected: `на` matches no leaf of `into` (its only
  leaf is `in_container`, marker `в`). The `на`-leaf lives only in `place`'s
  `onto`, which `hammer` does not reference — so the data itself keeps гвоздь
  "забиваемым" only into a container, not onto a surface.

**"Положить стакан на стол" / "в мешок"** — same slot, different prepositions,
different classes. Its combined role reuses the same leaves (`on_surface`,
`in_container`) that hammer's `into` also draws on:

```grife
onto:
.roles: [@on_surface, @in_container]

place: verb
.name: положить
.syn: [поставить, класть]
.template: [@what, @onto]
.do: what, onto => { ... }
```

- "положить стакан на стол" → `на` → check `стол ∈ surface` → slot `onto`.
- "положить стакан в мешок" → `в` → check `мешок ∈ container` → slot `onto`.
- "положить стакан в лодку" → `в` → check `лодка ∈ surface` → **also** slot
  `onto`: the stdlib's `onto` role has a `role_in_surface` ("в" + surface) leaf
  alongside `on_surface` and `in_container`, so an enclosing surface such as a
  boat accepts either preposition (exactly like `get_in`'s `role_board`).
- "положить стакан на мешок" → `на` requires `surface`, `мешок` is `container`
  → rejected (data-driven, no hard-coding).
- "положить стакан в север" → `в` requires a `container` **or** a `surface`,
  `север` is neither → not ok.

### 8.8 The two honest limitations

Even with roles, two things need a deliberate decision rather than falling out of
a template:

- **Two roles sharing one marker in the same verb** is ambiguous. Solution as a
  data rule: within one verb, each marker must belong to at most one role. The
  "куда"/"где" pair (`на`+`vin` direction vs `на`+`pr` location) is expressed as
  two different roles with different `.case`; a single verb that would need both
  either uses distinct markers or is split into separate verbs.
- **Beyond two roles** ("забить гвоздь в стол молотком ..."):
  `.template: [@a, @b, @c]` is just a list of any length, and because binding is
  positional via `.template` order (missing roles read as `none`, §8.5), adding
  a third role does not disturb the scheme (see §8.4).

### 8.9 Physical handling verbs (`take` / `put`) and reachability

The stdlib ships the handling verbs as ordinary `verb` objects in `stdlib/stdru/verbs.grife`,
implementing the common IF loop of taking and placing items. Two engine behaviours
make them work, and both are described (not invented) by this design; their Go
implementation in the executor is recorded here:

- **Role class and role-list references accept both a reference and an id
  string.** A role's `.of` (the class its object must inherit) and a combined
  role's `.roles` (its leaves) may be written either as `@`-references or as bare
  ids; the executor normalizes both (`executor.asRefs`). The class filter
  (`classFits`) is honoured: "на" only accepts a `surface`, "в" only a
  `container`.
- **Physical reachability is probed with a grife helper, not hard-coded in Go.**
  The executor's `resolveObject` does **not** restrict subjects by location — a
  bare "взять шкатулку" finds the object wherever `name_*` says it is. Deciding
  *whether an object is, in fact, here to take* is a **stdlib grife** concern: the
  verb bodies call `find_holder(item, loc)`, which walks the current room's `.inv`
  and, recursively, the `surface`/`container` items inside it, returning the
  object whose `.inv` actually holds `item` (or `none`). That keeps the
  "what is reachable" rule author-overridable (design §Visibility), as the engine
  stays deliberately ignorant of rooms/inventories. (Whether an object may be
  *addressed by name at all* — not just taken — is the separate `game.visibles`
  gate of §8.10.)

The handling verbs/roles in `stdlib/stdru/verbs.grife` and `stdlib/stdru/roles.grife`:

```grife
role_what:              # a bare accusative argument
role_from_surface:      # "со"/"с" + a surface
role_from_container:    # "из" + a container
role_on_surface:        # "на" + a surface
role_in_surface:        # "в" + a surface (an enclosing surface such as a boat)
role_in_container:      # "в" + a container
role_onto:              # combined: role_on_surface, role_in_surface, role_in_container

take: verb              # .name: взять   — pick up a reachable item
take_from: verb         # .name: достать — take out of a container
put: verb               # .name: положить — place onto a surface or into a container
```

- `take what` (no `from`) finds `what` via `find_holder(what, player.location)` and
  moves it to `player.inv`; `take what со surface` / `из container` removes it from
  that object's `.inv`. Either way the item must actually be reachable — a missing
  item answers "Здесь этого нет.".
- `put` requires the item to be **held** (`what in player.inv`) and moves it into
  the target's `.inv`; the target is bound by the marker it was authored with
  ("на"→surface; "в"→container **or** surface via `role_in_surface`). A `put`
  **without a target** moves the item into the room's own `.inv`
  (`player.location.inv`), where it remains reachable for a later bare `take`.
- To be reachable, static (non-`portable`) room items must be listed in the
  room's `.inv` (e.g. `kitchen.inv: [@table]`); loose items go in the room
  `.inv`, and container/surface
  contents in their own `.inv`. This is the straightforward "what is in the room"
  convention that `find_holder` walks.

### 8.10 Parts (`.parts`, `part`) and the visibility gate (`game.visibles`)

`.parts` is an author-facing list of an object's **physically joined** articles —
a handle on a chest, a finger on a hand, a maw on a wolf — that are present
wherever the holder is, without occupying one of the holder's inventory slots and
without being listed as a loose article of that holder. The joinable class is
`part` (named `attachable` in earlier drafts; `.attached`/`attached` renamed to
`.parts`/`part` because a joined item is a *part*, not mere attachment).

Semantics, enforced in `stdlib/stdru` grife and the executor's role gate (the
engine stays ignorant of rooms/inventories, §Visibility):

- **Not an inventory article.** Parts live in `.parts`, not in the holder's
  `.inv`, so the generic inventory describe (`describe_inv`) never lists them: a
  room, surface or container describes only what its own `.inv` holds. A part is
  also *not* reachable through `find_holder` (which only walks `.inv`); an item
  meant to be taken out of a holder belongs in `.inv`, not `.parts`.
- **`take` refuses parts** — a noun found in a holder's `.parts` can never be
  taken («не оторвать»): a body part or a joined handle stays where it is.
- **Parts are addressed explicitly, never usable in place.** There is no generic
  "in the hand" machinery (no `.manipulable` field, no `player_holds` helper): the
  author signals a part's use through the command itself. A part that is not in
  `player.inv` simply fails hand-verbs' own inventory check (`put` answers
  «надо сначала это взять»), so to act on one the player must name the part and
  its holding context in full — the canonical left-over example, putting own
  finger into a wolf's maw, is the complete command `положить палец в пасть
  волка`, which resolves `what=finger` and `onto=maw` (via `maw`'s `name_format`
  and the `in`-marker's `container` filter). A game that wants a short cut may
  special-case a single part in a verb's own `do` (the vkk sample does in its
  overridden `!put.do`, gating on `onto == maw`), but that is per-game, author
  logic — the stdlib/engine provide no general rule.
  *(An earlier design recorded a `.manipulable` opt-in plus a shared
  `player_holds(what)` helper; it was deliberately not adopted and removed.)*
- **Visible through `game.visibles`.** Each turn the game recomputes
  `game.visibles`, the set of objects the player can currently see and — as a
  first line — act on. `*game.build_visibles` builds it as a **transitive
  closure**, seeded in order with:
  1. **Location-filtered omnipresent items** — everything inheriting
     `omnipresent` (`find_by_ancestor(omnipresent)`). An omnipresent item is
     admitted only when it matches the current room: a `player.location` that
     inherits `indoors` admits an item carrying `.indoors: true`, one that
     inherits `outdoors` admits an item carrying `.outdoors: true`, and an item
     carrying neither flag is always admitted. This is what shows `sky`
     (`.outdoors: true`) outdoors but `ceiling` (`.indoors: true`) only indoors.
  2. **Everything inheriting `abstract`** — conceptual items, always addressable.
     The stdlib's direction verbs (`north`/`west`/…, inheriting `world_dir: abstract`)
     qualify here, so directions stay visible without any special case in
     `build_visibles`.
  3. **The player itself** and **`player.location.inv`**.
  The seeds' `.inv` and `.parts` are then added repeatedly (a breadth-first
  closure) until no new internals appear; `get_visibles` (used throughout) drops
  `.hidden` items along the way. Anything else an author wants always addressable
  is simply added to `game.visibles`. The canonical omnipresent objects — `sky`,
  `earth`, `ceiling`, `floor` — ship in `stdlib/stdru/stdobjs.grife`.

**Executor role gate.** Once `game.visibles` is non-empty, the executor treats it
as the *addressability whitelist* for role arguments: parsing a command resolves
each role's noun to an object, and if that object is absent from `game.visibles`
the verb is **not** run — the game's `*game.not_visible` hook answers instead.

```grife
.not_visible: what => { "Ты не видишь здесь {what.rn(VIN)}." }
```

Mechanics:

- A role argument not present in `game.visibles` is answered by `not_visible`, so
  the player cannot act on an object that is not currently in the room, carried, or
  otherwise visible.
- A verb that intentionally addresses not-yet-seen or not-yet-reachable objects
  declares `.handle_not_visible: true` to skip both gates (none in the stdlib
  yet; the mechanism is reserved).
- The gate is **inert while `game.visibles` is empty** (the default and the
  pre-`build_visibles` state): games that do not populate the list are unaffected,
  and the very first turn before any `build_visibles` does not reject everything.

**Reachable subset (`game.reachables`).** Alongside `visibles`,
`*game.build_reachables` maintains `game.reachables` = `visibles` minus anything
inheriting `distant` (mountains on the horizon — seen, not touched) or `abstract`
(topics for thought, and — since `world_dir: abstract` — the direction verbs too —
addressed, not handled). It is the stdlib's statement of what the player can
*physically* interact with this turn, recomputed alongside `visibles` at
`on_start` and after every `after_turn`.

**Reachability gate.** Once `game.reachables` is non-empty, the executor layers a
second gate on top of the visibility one: a role argument that *is* visible but
absent from `game.reachables` (e.g. the distant sky, an abstract topic) is
answered by the game's `*game.not_reachable` hook instead of running the verb.

```grife
.not_reachable: what => { "До {what.rn(ROD)} не дотянуться." }
```

A role that declares `.omnireach: true` exempts its argument from this gate, so a
verb may still address a physically unreachable object. The stdlib uses this for
`look` (`role_what_omnireach`) — one *looks at* the distant sky even though one
cannot *take* it — and for `go` (`role_go_where`, a `world_dir` homing role), since
moving toward a shown direction is not reaching for an object. `reachables`
remains a game-layer signal too (e.g. the pool behind autocompletion suggestions
or an interaction menu).

Declaring a part:

```grife
wolf: portable
.parts: @maw            # the maw is wherever the wolf is, but is not its inventory

maw: part container      # a `part` may itself be a container/surface, per the author
.name: пасть
```

So in a game with `game.visibles` populated, `взять пасть` is answered by
`not_visible`, and even when the maw is in `game.visibles` it is not listed among
the room's loose items (`describe_inv` reads only `.inv`).

*(The distinct `put`/`put_on`/`put_in` names all reduce to this single `put` verb:
its combined `onto` role expresses the on/in distinction through the marker and the
class filter, exactly as §8.7's `place` example describes.)*

---

## 8.11 Undo (`undo()` and the "отменить" verb)

`undo()` is the mechanism to rewind the game by one real turn. Undo history is a
**first-class part of the state**: it is serialized and reloaded like any other
field, so saving and resuming a session keeps what can still be undone. It is not,
however, created by a freshly compiled game — a release starts with an empty
history, and snapshots come into being only as the player takes turns.

**The turn snapshot.** The player loop calls the executor's `SnapshotTurn(state)`
once before each real (non-blank) turn — *before* `BeforeTurn` runs the
`before_turn` hook. That makes undo a *full rollback of the turn*: undoing reverts
the effects of `before_turn`, of the verb's `do`, and of `after_turn` together.
Blank lines take no snapshot, so they never consume undo depth. `SnapshotTurn`
serializes the whole state into an opaque snapshot via the serializer's
`MarshalSnapshot` and pushes it onto the state's `History` field (a `*TurnHistory`).

**The snapshots never self-capture.** `MarshalSnapshot` is the one that matters
for the growth guarantee: unlike the full save `Marshal`, it **excludes the state's
`History` field** from the wire. A snapshot so produced is just the plain game
state, with no trace of the stack that already holds its earlier snapshots. If a
pre-image *did* carry the history, each snapshot would embed all of its
predecessors, the stack would grow quadratically, and a save would bloat without
bound. Because `History` lives on the live state (kept intact by `SnapshotTurn`),
a full save `Marshal` does still include it — round-tripping a session's undo
history — while every individual pre-image stays the size of a plain game.

**The history is a bounded stack.** `TurnHistory` keeps up to `undoDepth + 1`
snapshots, where `undoDepth = 5`. The extra slot is deliberate: the undo command's
own turn pushes a pre-image that `Undo()` immediately discards (see below), so one
slot must be reserved for that transient picture or it would silently shrink the
real depth. As a result of the `+1` sizing, exactly `undoDepth` (five) consecutive
`undo` commands really rewind the game by that many turns; the oldest snapshot is
evicted once the stack is full.

**Undoing one turn.** The `undo` builtin does *not* mutate state itself. It sets an
out-of-band request flag (flushed through the sixth return of the interpreter's
`EvaluateRun`/`EvaluateMethod`, exactly like the `exit` flag) and reports whether a
rollback is possible. The executor acts on the flag *after* the verb's `do` run
completes — swapping maps mid-run would leave evaluation holding pointers into a
discarded state. On the flag, the executor calls `Undo()`, which
- discards the topmost snapshot: the pre-image of the undo command's own turn,
  which the player asked to undo rather than replay; then
- pops the next snapshot (the pre-image of the turn to roll back to) and copies its
  object/function/constant maps back into the live state, replacing them in place
  (the player already holds the same `*State`). The live `History` is kept, so
  further undos and fresh snapshots still stack on top.

**"Nothing to undo".** A rollback needs at least two stacked snapshots: the undo
turn's own pre-image plus the previous turn's. When the history has fewer than two
snapshots, `undo()` returns `false` without setting the flag; the standard "отменить"
verb renders `Дальше не отменить.` and no state change happens. On success the verb
renders `Ход отменен.`

**The standard verb.** The stdlib defines the `undoes` verb (object id `undoes`)
under the `.name`/`.syn` `отменить` / `отмена, откатить, откат`. Its `do` calls
`builtin.undo()` — the `builtin.` prefix is mandatory, because a bare `undo()`
call would resolve `undo` to the verb's own object (name resolution rule of §8.2)
and fail with "object is not a function".

```grife
undoes: verb
.name: отменить
.syn: отмена, откатить, откат
.do: => {
    if builtin.undo() { "Ход отменен." }
    else { "Дальше не отменить." }
}
.fast: true
.past_end: true
```

**Undo after the game has ended.** The verb carries `past_end: true`, so the
end-game guard (§4.1) lets it through even once the game's `.ended == true`, while
ordinary commands are refused with `.end_error`. This matters because the final
turn of a game is the one a player most often wants to take back — undoing it
rolls the state back to the pre-image taken before that turn, which also clears
`.ended`, letting the player keep playing from there. The rollback mechanism is
unchanged: for the undo command to run after the end, the player's loop still
snapshots its own (post-end) pre-image before executing it.

Undo is a turn of its own: like any real command it consumes a snapshot (its own
discarded pre-image) and is subject to the same `before_turn`/`after_turn` cycle
(`before_turn`/`after_turn` are no-ops once the game has ended, §4.1). It is not
free — issuing it repeatedly without intervening real turns eventually reports
`Дальше не отменить.`

---

## 9. Description rendering (`.describe`)

### 9.1 One rendering entry point

Every descriptive object (a room, an item) presents itself to the player through a
single field, `.describe`. The executor/script renders it uniformly with a call:

```grife
what.describe()
```

because of a language rule (see `architecture.md` § on method calls): **a
non-function field called with `()` yields its own literal value**. So `.describe`
may be authored in any of these forms and still render through the same call:

- **A plain string** — `.describe: "Какая-то надпись"`; the call simply returns the
  string, no computation.
- **A lazy `=>` snippet (no parameters)** — `.describe: => { ... }`; reading it
  computes the string, the call returns it.
- **An explicit `=>` function (with parameters)** — `.describe: what => { ... }`;
  the call invokes the body.

No `is_function` branching is needed: the uniform `obj.describe()` works for all
three because calling a non-function yields the value itself.

### 9.2 No engine knowledge of "rooms"

The engine does not know that rooms exist, what `.title`/`.desc` mean, or how to
collect exits. The `room` base carries its own `.describe`, which the author may
override:

```grife
room:
.title: "<комната>"
.desc: "<нет описания>"
.describe: =>
    # build headlines/exits from .n/.s/.w/.e
    ...
```

Rooms and items are thereby the same shape — whichever object an action refers to
(`player.location`, a `what` argument, a `move_player` target) renders via
`obj.describe()`. The movement verb and the "look around" verb call it directly.

The inventory is rendered through a single helper, `describe_inv(.inv)`, which
returns the comma/`и`-joined list of **describable (non-`predescribed`)** items —
or `none` when there is nothing to describe (**`predescribed`** objects, such as a
table or a boat, are already described in the room's own `.desc` and are excluded).
The callers own the "empty" wording and print it based on the returned value:
`room.describe` renders "Здесь пусто" (a marker of an empty room) instead of the
items, else "Здесь есть {list}"; `*player.describe` renders "У тебя есть {list}"
and prints nothing extra when the list is `none`; the `container`/`surface`
"В …" / "На …" lines fall back to "пусто". The engine has no knowledge of any of
this — it is all ordinary grife code, so an author may restyle it freely.

### 9.3 `describe` and `look`

`look` (see §8) uses the same convention:

```grife
look: verb
...
.do: what => {
    if not what { look_around.do() }   # no object → look around the room
    else if what.describe { what.describe() }
    else "Это ничем не примечательно"
}
```

A per-object `.describe` override (any of the three forms in §9.1) gives that
object a custom inspection text; an object without one falls back to the neutral
line.

---

## 10. Design principles, restated

- **No game rules in the engine.** The executor interprets verb data; `surface`,
  `container`, preposition→role→class mappings, word order — all live in grife
  data.
- **Cases only for generation.** `.case` drives `rn` when building
  phrases; parsing is driven by markers and classes. The single exception is bare
  role disambiguation (§8.5).
- **Uniform list fields.** `.syn`, `.template`, `.roles`,
  `.names` are read as lists (§5: `none`/absent → empty, single →
  one-element, array → as-is). This is why "single or array" authorship is
  consistent everywhere.
- **Absent = `none`.** An unspecified `.names` is a bare role; a role omitted
  from the player's command is `none` inside `do` (§8.5); missing forms are
  filled by the post-parse hook.