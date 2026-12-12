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
  (`__game`, `__verb`, `room`), the verb/command model, and grammatical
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
on. It ships as one grife file (`stdlib/stdru.grife`), compiled together with the
author's game file. A game author may either compile the stdlib alongside their
own file or copy and edit it.

Objects whose name starts with `__` are **service objects** understood by the
executor. The `__` prefix is a collision-avoiding convention (the executor owns
these names; authors should not declare `__`-prefixed identifiers unless
redefining the stdlib itself). The executor does not reserve `__` mechanically —
it is sugar, not enforced magic.

The stdlib provides:

- `__game` — the gameplay object: metadata + lifecycle hooks (see §4).
- `__verb` — the prototype (base object) every verb inherits (see §6).
- `room` — the base room object.
- Compass direction verbs built on `go` (see §6.3).
- Helper/rendering functions (`describe`, `move_player`) and the `__player`
  contract (see §3).

---

## 2. The world model in stdlib

The world is described as ordinary grife objects. Nothing is predefined by the
engine; `room`, `item`, `container`, and the vocabulary of classes are just
objects the author writes in grife and inherits as needed.

The minimal world contract the executor requires:

- **`__player`** — the eyes through which the world is seen and the actor. Its
  `location` field points at the current room. The executor reads
  `__player.location` when an action needs a room reference; it does **not**
  interpret `location` magically — it is an ordinary player↔room link.
- **`__game` inheritor** — exactly one object inheriting `__game`; carries the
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
  `__player.location` and renders the new room's title/description.
- Compass words (see §6.3) map to the `go` verb, which resolves the direction
  field of the current room and moves the player.

---

## 3. The `__player` contract

The script must declare an object inheriting `__player` and set `.location` to
the starting room:

```grife
__player:
.location: @kitchen
```

The stdlib ships a commented-out `__player` template so the author fills in a
real starting room. The executor's start/release validation (also run by the
compiler) requires that `__player.location` name an existing room.

---

## 4. Lifecycle hooks on `__game`

The engine recognizes a fixed set of **hook** fields on the `__game` inheritor.
Each is evaluated like a verb's `do` (a `=>` function, or a plain string rendered
to text). The stdlib declares defaults on the base `__game`; a game inherits it
and overrides what it needs.

- `onStart` — runs once during startup, before the first turn. Single point of
  startup output composition.
- `beforeTurn` — runs before each real (non-blank) turn, once the line's verb is
  known. Receives the resolved `verb` (or `none`).
- `afterTurn` — runs after each real turn. Receives the resolved `verb`; the
  default body increments `.turn` unless the verb is `.fast`.
- `unknownVerb` — called when the command's first word matches no `__verb`;
  receives the unresolved word bound to a single `name` parameter.
- `unknownNoun` — called when a subject names no object; receives the word as
  `name`.

Hooks resolve fields against the **inheritor**, never the base `__game`, so an
override takes effect and a relative read like `.title` returns the inheritor's
value. This is what lets `afterTurn`'s `.turn++` mutate the gameplay object, not
the stdlib base:

```grife
game: __game
.afterTurn: verb => { debug("Конец хода {.turn}"); super() }
```

`super()` re-dispatches the base hook's body (see `architecture.md` §7).

Signal example for a hook body (from `stdru.grife`):

```grife
.unknownVerb: name => { "Не понимаю глагол { name }, попробуйте переформулировать." }
.unknownNoun: name => { "Не вижу здесь { name }." }
```

A missing `__game`/inheritor or missing hook is a silent no-op; a hook that
yields `none` produces no output text. Without a `__game`, the executor falls
back to a generic English error.

---

## 5. Data-authoring conventions

Several fields in this document are "list-like": they may hold **a single value,
an array, `none`, or be absent**. This uniformity is a core stdlib convention.
The executor reads such fields through a normalizing helper — `asList` — that
maps:

```
none  (field absent or explicitly `none`)  -> []        (empty list)
array                                       -> the array
single value                                -> [the value]
```

Wherever this document says a field "may be a single value or an array", it is
consumed via `asList`. This keeps authorship loose (write `.syn: иди` or
`.syn: [иди, пойти]`) while the executor always sees a list. Absent is expressed
as `none` and is falsy, so `if not .optional` in grife detects it naturally.

---

## 6. Verbs: the command model

### 6.1 The current minimal model (implemented)

A **verb is an object inheriting `__verb`**. The executor performs a minimal
parse per command:

1. **Whitespace compaction** — the line is split into words; the first word is the
   verb, the rest are its arguments.
2. **Verb resolution** — the first word is looked up among all objects inheriting
   (transitively) from `__verb`, matched by the verb's `name` or any of its
   `syn` synonyms.
3. **Subject resolution** — each remaining word is looked up among all objects by
   `name` (no conjunctions, cases or prepositions yet).
4. **Invoke `do`** — the verb's `do` function is called with the subject objects
   as positional arguments; its returned string is the result text. If it calls
   the `exit` builtin, the result carries an exit request and the player stops.

The verb carries its metadata as ordinary fields:

```grife
__verb:
.do: "This verb is not implemented"
.fast: false
```

```grife
go: __verb
.name: идти
.syn: [иди, пойти]
.do: dir => { ... }
```

- `.name` — the primary spelling the player uses to address the verb.
- `.syn` — alternative spellings: a single value or an array; each value is a
  string, or a reference to a helper object whose `name` is the alias (used when
  the alias must be declinable and therefore cannot be a bare string).
- `.do` — the action. It is **not** lazy (an explicit `=>` function), so it may
  mutate the state.
- `.fast` — a hint: the verb does not consume a turn, so `afterTurn` skips
  `.turn++`.

### 6.2 Direction verbs and the bare `.`

Compass direction words are ordinary `__verb` objects whose `do` hands **itself**
to the `go` verb via the bare dot:

```grife
north: __verb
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
go: __verb
.name: идти
.syn: [иди, пойти]
.do: dir => {
    if not dir.field { return "Нет такого направления." }
    curLoc: __player.location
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

### 7.3 Adjectives (`adj`, numbered slots)

Adjectives follow the same scheme. A noun may carry `adj` and its case forms
`adj_rod … adj_pr` (`adj` is the nominative, no `adj_im`). Because the number of
modifiers is not fixed, numbered slots are allowed: `adj1`, `adj1_rod …
adj1_pr`, `adj2`, … Example with an adjective:

```grife
silverKey: item
...
.adj: серебрянный
.adj_rod: серебрянного
.adj_vin: серебрянный
...
.name_format: "adj name"
```

### 7.4 `name_format`: word order

`name_format` declares the order of the words of the full name. It is a **plain
space-separated string** of field names — `name adj adj1`. It is deliberately
**not** `{...}`, so the template is not confused with a lazy snippet. Each token
is the name of the corresponding field: `name` is the noun, `adj` the first
adjective, `adj1` the second, and so on.

- `".name_format: adj name"` renders "серебрянный ключ".
- `".name_format: name adj1"` renders "ключ чистого золота".

### 7.5 Rendering: `render_name(obj, format, case)`

`render_name` is the built-in that renders the full name. It takes the object, a
`name_format` template, and the desired case code, and substitutes each field
name in the template with that word's **case form** — for case `rod`, `name` →
`name_rod`, `adj` → `adj_rod`, `adj1` → `adj1_rod`, and so on. So
"Здесь нет серебрянного ключа" is produced directly as
`render_name(silverKey, silverKey.name_format, "rod")`.

A plain phrase can also be assembled manually:

```
"Здесь нет {.adj_rod} {.name_rod}"
```

The grife script chooses which case to render depending on the sentence.

### 7.6 Generation stays in the engine; the scheme stays in stdlib

- **Russian morphology generation is a single Go built-in in the engine**:
  `decline_ru(word)` produces the case forms. It stays in Go because full Russian
  morphology is far too complex to reimplement in the mini language, and a
  hand-tuned Go function is the only sane way to get it right.
- **Everything around it (which forms to fill, `name_format` resolution) is stdlib
  grife.** This lets an author override the scheme or support another language on
  top of the same `render_name` mechanism.
- A **post-parse pass** fills in the missing forms: after all objects are parsed,
  a grife hook walks the objects and populates the missing `name_rod … name_pr`
  (and `adj_*`) fields — only where the author did not define them explicitly —
  and resolves/validates `name_format`. This keeps the authored file concise
  while still letting the author override any specific form.
- The **executor** looks up an object mentioned by the user not only via `name`
  but also via the `name_*` forms, so the player can address an object in any
  case ("возьми ключа" from the genitive still resolves the key).

---

## 8. The designed verb/template model (roles and clauses)

> **Status.** The model below is the **designed** long-term direction for the
> executor's command parsing (per `architecture.md` §11.5, the morphology-driven
> design is the goal, not yet implemented). The current executor implements the
> minimal model of §6. This section records the design so the stdlib data shape
> is settled before implementation. Nothing here is hard-coded in the engine: the
> full description lives in the verb's data, and the executor stays a small,
> generic interpreter of that data.

### 8.1 Design axioms

- The **verb always comes first** in a command.
- The order of the **arguments is free**: "положить стакан на стол" and
  "положить на стол стакан" bind identically.
- **Cases are not used to parse** commands (except the one disambiguation in
  §8.5). Cases are used only to **generate grammatically correct phrases**.
- **Prepositions** (and, more generally, clause markers) identify an argument's
  **role**. The class of the object (`of`) further constrains which objects fit a
  role.

### 8.2 Roles and clauses — two kinds of objects

The verb's argument structure is described by **roles**. A role is a named grife
object; its id is meaningful because the executor uses it as the name of the
corresponding `do` parameter. There are two idioms:

**Inline role (majority) — the object is itself a single clause.** It carries
the marker and case fields directly; `what` is both role and clause:

```grife
# Bare argument: no marker. `.names` is absent → a bare (0-element) marker.
what:
.case: vin

# Marked argument: marker "на", accuses the object's class to surface.
into_surface:
.names: на
.case: vin
.of: surface
```

**Bundle role — a role that groups several reusable clause objects.** Used when a
role accepts several different markers (different prepositions or frames):

```grife
clause_on_surface:
.names: на
.case: vin
.of: surface

clause_in_container:
.names: в
.case: vin
.of: container

role_into:
.clauses: [@clause_on_surface, @clause_in_container]
```

The fields of a **clause** (which inline roles carry directly and bundle roles
delegate to):

- `.names` — the marker: the exact sequence of words that introduces the
  argument. A **single string** or an **array of strings**; multi-word markers
  are natural array elements (`[с, помощью]`, `[при, помощи]`). **Absent or
  `none` means a bare argument** — no marker, the argument is the first
  unmatched word (e.g. "молотком", "гвоздь"). Read via `asList`.
- `.case` — the case code that the argument's noun should be rendered in when
  building a phrase (see §7). This is the field that drives `render_name`.
- `.of` — optional. The name (a bare string, **not** a reference) of a parent
  class that an object must inherit for it to fit this clause. Absent = any
  object fits. This is how "на" only takes a `surface`, "в" only a `container`.

A `role` field is either `.clause` (a single reusable clause object) or
`.clauses` (a list of them). Both are read via `asList`.

### 8.3 The verb template and `do` binding

A verb lists its roles in `.template` — a single reference or an array of
references (via `asList`). Each element is either an **inline role** (the object
carries `.case`/`.names`/`.of`) or a **bundle role** (the object carries
`.clauses`/`.clause`):

```grife
hammer: __verb
.name: забить
.template: [@what, @role_into, @role_with]
.optional: [@role_into, @role_with]
.do: what, into, with => { ... }
```

Binding rules:

- The **order of `.template` = the order of `do` parameters**. The executor
  re-orders the parsed arguments to match, regardless of the player's word order.
- The `.do` parameter name is the **object's id** for an inline role, or the
  bundle role's id. So `do: what, into, with` binds to the roles `what`,
  `role_into`, `role_with` by id, then positions them in `.template` order for
  the positional `do` call.
- A **rule/constraint**: `len(.template)` must equal the number of `do`
  parameters (the interpreter enforces "too many arguments"), and the order
  matches.

### 8.4 Optional roles

`.optional` lists the roles (a single ref or array, via `asList`) that may be
**omitted** by the player. Roles not listed are required; a missed required role
is a diagnostic ("чего забить?").

Because `do` binds positionally, an omitted role **in the middle** must be
materialized as an explicit `none` argument so later roles do not shift. The
`evaluate` path already turns trailing missing parameters into `none`
(see `architecture.md`); the executor fills the interior gaps to keep positional
alignment. Inside the `do` body, a missing optional role reads as `none` and is
falsy:

```grife
.do: what, into, with => {
    if not into { "Куда забить?" }
    ...
}
```

### 8.5 How the executor parses a command

The executor is a **generic interpreter of the verb's data**, with nothing about
specific verbs, prepositions or classes hard-coded:

1. Take the tokens after the verb (the verb is first — axiom §8.1).
2. Treat the arguments as a **bag** (order-free).
3. For each token run, try to match a **clause**: scan the role's clauses; if a
   clause's marker sequence matches the forthcoming tokens, that is the role, and
   (if `.of` is set) the object must inherit the named class.
4. A **bare** clause (empty marker) matches a token with no marker. If, within a
   single verb, there is more than one bare role, the case code disambiguates by
   declining the candidate (e.g. "гвоздь" → `vin` → `what`; "молотком" → `tv` →
   `with`). This is the single deliberate exception to "cases are not used to
   parse", and it applies **only** among bare roles.
5. Bind the found arguments to `do` parameters by role id, in `.template` order,
   filling missing optional roles with `none` (§8.4).

Correction falls out of the data itself: a role with a marker but no matching
input (e.g. a second bare argument that a marked `onto` role expects) is
rephrased by the executor using the role's `.case` — the data knows "this role
wants a marker + a class", so "положить стакан стол" can be offered as
"положить стакан **на** стол".

### 8.6 Expressive examples

**"Забить гвоздь в стол с помощью молотка"** — the designated hard case of two
object-arguments. It works *without* case-based disambiguation because the
instrument is carried by an explicit multi-word marker:

```grife
surface:
container:
tool:

what:
.case: vin                       # bare; no `.names`, no `.of`

clause_in_container:
.names: в
.case: vin
.of: container

clause_with_bare:
.case: tv                        # "молотком" — bare instrumental

clause_with_help:
.names: [с, помощью]
.case: rod
.of: tool

role_into:
.clauses: [@clause_in_container]

role_with:
.clauses: [@clause_with_bare, @clause_with_help]

hammer: __verb
.name: забить
.template: [@what, @role_into, @role_with]
.optional: [@role_into, @role_with]
.do: what, into, with => { ... }
```

- "забить гвоздь в стол с помощью молотка" → `what=гвоздь`, `into=стол`
  (marker `в`), `with=молотка` (marker `[с, помощь]`) — one bare argument, no
  declension needed for parsing.
- "забить гвоздь молотком" → two bare arguments (`гвоздь` bare-`what`-`vin`,
  `молотком` bare-`with`-`tv`); disambiguated by case among the two bare roles.

**"Положить стакан на стол" / "в мешок"** — same role, different prepositions,
different classes:

```grife
clause_on_surface:
.names: на
.case: vin
.of: surface

clause_in_container:
.names: в
.case: vin
.of: container

place: __verb
.name: положить
.syn: [поставить, класть]
.template: [@what, @role_onto]
.optional: [@role_onto]
.do: what, where => { ... }

role_onto:
.clauses: [@clause_on_surface, @clause_in_container]
```

- "положить стакан на стол" → `на` → check `стол ∈ surface` → role `where`.
- "положить стакан в мешок" → `в` → check `мешок ∈ container` → role `where`.
- "положить стакан на мешок" → `на` requires `surface`, `мешок` is `container`
  → rejected (data-driven, no hard-coding).
- "положить стакан в север" → `в` requires `container`, `север` is not → not ok.

### 8.7 The two honest limitations

Even with roles/clauses, two things need a deliberate decision rather than
falling out of a template:

- **Two roles sharing one marker in the same verb** is ambiguous. Solution as a
  data rule: within one verb, each marker must belong to at most one role. The
  "куда"/"где" pair (`на`+`vin` direction vs `на`+`pr` location) is expressed as
  two different roles with different `.case`; a single verb that would need both
  either uses distinct markers or is split into separate verbs.
- **Beyond two roles** ("забить гвоздь в стол молотком ..."):
  `.template: [@a, @b, @c]` is just a list of any length, and because binding is
  by role id and optionality is explicit, adding a third role does not disturb the
  scheme (see §8.4).

---

## 9. Design principles, restated

- **No game rules in the engine.** The executor interprets verb data; `surface`,
  `container`, preposition→role→class mappings, word order — all live in grife
  data.
- **Cases only for generation.** `.case` drives `render_name` when building
  phrases; parsing is driven by markers and classes. The single exception is bare
  role disambiguation (§8.5).
- **Uniform list fields.** `.syn`, `.template`, `.optional`, `.clauses`,
  `.clause`, `.names` are normalized through `asList` (`none`/absent → empty,
  single → one-element, array → as-is). This is why "single or array" authorship
  is consistent everywhere.
- **Absent = `none`.** An unspecified `.names` is a bare clause; an omitted
  `.optional` role is `none` inside `do`; missing forms are filled by the
  post-parse hook.