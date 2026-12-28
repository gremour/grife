# Grife — architecture of the language

This document records the chosen decisions for a specialized declarative language
for an Interactive Fiction engine in Go. Decisions only, no code.

---

## 1. Scope and purpose

The language consists of two layers:

1. **Declarative data layer** — describes the world: objects, fields, inheritance.
   It is a key/value dictionary; values are numbers, strings, arrays, nested dictionaries.
2. **Imperative code layer** — `{ ... }` snippets and `=>` functions, evaluated
   lazily when a field is read, not at load time.

Data and code are separate but bound: code addresses the same object dictionaries.

---

## 2. Data model

- All data is a tree of dictionaries.
- Values may be: numbers, strings, booleans, arrays (in the spirit of Go
  slices), nested dictionaries, functions, lazy snippets, and `none`.
- The type is not declared explicitly — it is **inferred from the value** at
  declaration time. There are no explicit type identifiers in the language.
  Inferences at parse time:
  - an unquoted numeric literal → a number: `4` is **int**, `4.0` is **float**;
    a leading unary minus gives a negative literal: `-4` is **int**, `-4.0` is
    **float**;
  - an unquoted `true` / `false` → boolean;
  - a quoted literal → string (quotes force a string even from a numeric
    literal, `"3"`);
  - anything else → string.
- **Quotes are optional in the declarative data layer, mandatory in the code
  layer (snippets and expressions).** Declaring a field value `kitchen.desc:
  A bare room.` is a convenient YAML-like shorthand, so the unquoted "anything
  else → string" rule exists. But inside `{ ... }` snippets and `=>` function
  bodies a string literal **must** be quoted: `desc: "A bare room."` is never
  valid as an unquoted expression, because the parser would read `bare` and `room`
  as identifiers (variables/fields), not text. This keeps the two layers' grammars
  distinct and avoids ambiguity.

### Identifier naming convention

Identifiers with a fixed spelling — **object ids, field names, and the
built-in function names** — follow **`snake_case`** by convention (as in Python):
lowercase letters and underscores between words, e.g. `role_what`, `name_rod`,
`look_around`, `move_player`, and built-ins like `type_of`,
`is_array`, `is_function`, `arr`, `deep_equals`, `find_by_ancestor`, `id`,
`decline_ru`. Named constants are the one exception: they use **`UPPER_CASE`**
so they read as compile-time values (§8.4).

There is no fixed convention for purely local variable names inside a
snippet/function body, but **spelled-out identifiers that appear in the data
layer or the built-in namespace** always use `snake_case`. The language does not reserve single leading/trailing underscores, and reserves
no plain identifier and no leading `*` shape: a `*` is not an identifier
character, so it cannot start an object id or a parent name. The old `*`
**singleton base** syntax (`*game`, `*player`) is gone; the stdlib `game`/`player`
objects are ordinary base objects, customised in place by the author via
`!game:` / `!player:` overrides (see §11.5).

This is a **naming convention, not enforced syntax**: grife will parse a
`camelCase` id such as `typeOf` or `lookAt`, but the repository and the standard
library consistently use `snake_case`, and new code should follow it. The rule
applies to grife identifiers wherever they appear — object ids, field names, and
the built-in functions — and to the grife-facing string literals in the Go
implementation (built-in registry, lifecycle-hook field names). It does **not**
dictate Go style: Go functions, methods, and variables (`rt.deepEquals`,
`builtinWantArray`, `func runHook`) keep normal Go naming.

### Type system (static typing)

- The language is **statically typed**. A binding's type is fixed when it is
  declared (by value inference) and cannot change afterwards.
- **Boolean type** `bool` holds `true` / `false` (as in Go).
- **Arrays are homogeneous (static element type).** An array's element type is
  inferred from its first element; storing a value of another type in it is an
  error. Heterogeneous arrays are rejected.
  - **Empty array `[]` has element type `none`** — it is polymorphic until the
    first typed element is added. Once a typed element is added, the element type
    is fixed and **remembered** even if the element is later removed. A list of
    only `none` (`[none, none, ...]`) is not useful and is not encouraged.
  - A sparsely-mixed `[1, 2, none, 4]` is allowed only insofar as elements fit
    the array's element type; in practice this is rarely needed.
  - **Array literals in the data layer may omit the brackets**: a comma-separated
    value `names: в, на` is read as a list, **provided it is unambiguously one**. This
    keeps list fields (`.syn`, `.template`, `.roles`, `.names`, `.name_format`) terse
    — `names: в, на` equals `names: [в, на]`. The rules make the fallback safe:
    every element must be a single word (no spaces, no parentheses) and all
    elements must share one non-`none` type (or be `none`), mirroring bracket
    homogeneity. Anything that does not satisfy this — a sentence with commas
    (multi-word elements), parenthesised calls, a heterogeneous mix, a single word —
    stays a **plain string**, exactly as before. The author can always force a
    string with quotes, e.g. `.name: "Ready, steady, go"`.
  - **Reference lists may also omit the commas entirely.** When every whitespace-
    separated token is a reference — starts with `@`, or is a lone `.` (the self-
    reference) — the run is one array of references: both `@gray .` and `@gray
    @wolf` equal `[@gray, .]`/`[@gray, @wolf]`. This works unbracketed
    (`.name_format: @gray .`) and bracketed (`[@gray .]`), and applies wherever a
    list of references is written (`.syn`, `.template`, `.name_format`, ...). The
    `@`/`.` on every token disambiguates the kind, so a plain multi-word value
    like `.title: Hello world` still stays a string, and a single `@x` stays a
    single reference (never a one-element array). An **inheritance list** gets the
    same convenience: `thing: predescribed named` is `thing:
    predescribed, named` (parent names are single identifiers, split on commas
    and whitespace alike).
- **`none`** is a special value assignable to any variable of any type. The
  variable's type is preserved when `none` is assigned — `none` is simply
  compatible with every type and does not reset the binding's type. It is
  **falsy**: `none`, like the boolean `false`, reads as false in any
  condition/loop/boolean operator, and `for x in none` runs zero times. The
  value stays distinct from `false`, but both are the language's only falsy
  values.
- **Hybrid strictness**: static checks apply where the name is statically known
  (`x: v`, `.f: v` — type is fixed at declaration, checks at parse time).
  Dynamic access by string (`get`, `set`, `obj[expr]`) is checked at runtime,
  since the name/type is not known statically. This preserves the flexibility of
  reflection.

### Type introspection and conversion

- `type_of(x)` — returns the type of `x`. For an array it returns the **element
  type** (not `array`).
- `is_array(x)` — returns `true`/`false` whether `x` is an array (a separate
  helper, since `type_of` reports the element type).
- `is_function(x)` — returns `true`/`false` whether `x` is a `=>` function
  (as opposed to a literal field value).
- Conversion functions: `int(x)`, `float(x)`, `str(x)`, `bool(x)` convert between
  types. Numeric conversions truncate/parse as expected: `int("123")` → `123`,
  `float("123")` → `123.0`, `int(3.14)` → `3`.

### Numeric types and arithmetic

- Two distinct numeric types: **`int`** (Go `int`) and **`float`** (Go
  `float64`), chosen by the literal's shape (`4` int, `4.0` float).
- Arithmetic is **strictly typed in any binary operation**: both operands must be
  the same numeric type, otherwise it is a **static/runtime error** (`4 / 5.0` is
  an error). There is no implicit promotion of `int` to `float`.
- `+ - *` on matching types stay in that type (int+int → int, float+float →
  float).
- `/` on **int/int is integer division**, truncating the remainder (Go-like):
  `5 / 2` → `2`. `/` on float/float is real division: `2.0 / 4` is an error
  (mixed), so write `float(4)/float(2)` to get a fractional result.
- `%` (modulo) is defined for **int only**.
- Comparisons (`== != < > <= >=`) compare numbers of the **same type**.
  Comparing `int` and `float` (e.g. `4 == 4.0`, `4 < 4.5`) is an **error**; an
  explicit conversion is required (`float(4) == 4.0` or `int(4.5) < 4`), matching
  the strict-no-promotion rule of arithmetic.

### Array operations

- **Indexing**: `arr[0]` — element access (out-of-range is a runtime error).
- **Slicing** (as in Go): `a[n:m]`, `a[:m]`, `a[n:]` — a sub-array.
- **Length**: `len(arr)`. `len(none)` is `0` — an undeclared optional collection
  is empty, matching `for x in none` (0 iterations).
- **Append** — `a.append(x)` **mutates** `a` in place and **returns the array**
  `a` (so chains work: `a.append(1).append(2)`).
- **`+` never mutates.** For arrays, `a + b` (at least one operand an array)
  **creates a new array** with all elements of `a` and `b`, leaving `a` and `b`
  untouched: `[1,2] + [3,4]` → `[1,2,3,4]`; `[1,2] + 3` → `[1,2,3]`. `+` is
  overloaded by the operand types: number/string → arithmetic or string
  concatenation; array involvement → new array. This matches `+` semantics for
  numbers/strings, which also do not mutate their operands.
- **Remove by value**: `t.remove("hello")` removes the first matching element and
  returns a **bool** — `true` if the element was found and removed, `false` if the
  array did not contain the value (a silent no-op on absence). Use the result to
  test for presence, e.g. `if t.remove(x) { ... }`.
- **Remove by index**: `t.removeAt(0)`.
- **Insert at index**: `t.insertAt(1, "world")`.
- Element-type checks apply to all mutations: appending/inserting a value of a
  type that does not match the array's element type is an error (static where
  known, runtime otherwise).

### Array vs. single-element fields: rejected design

An author might want a field that "is a collection" but may declare it with a
single element, e.g. `.syn: @idi` intending "an array of one reference". We
**considered** letting a single non-array value behave as a one-element array in
every place that consumes an array (indexing, slicing, `len`, `for x in seq`).
This was **rejected.**

The coercion is ambiguous in the code layer, because value inference fixes a
binding's type at declaration and there is no separate "this is a collection"
signal. Two kinds collide with the singleton rule:

- `for x in <int>` — today `x` runs `0 .. n-1` (a counter). A singleton int
  would instead mean "iterate once with the int itself."
- `for x in @obj` — today it iterates the referenced object's **fields**. A
  singleton ref would instead mean "yield the ref itself once."

So the same single value would need two contradictory meanings depending only
on context, which is exactly what a homogeneous, statically-typed language
avoids. Arrays are **not** implicitly expanded from a single value: `[@idi]`
and `@idi` are distinct, and only `[@idi]` is an array.

**Chosen plan — static analysis, not runtime coercion.** A field whose declared
element type is known to be an array must stay an array. The parser's type
checker (the same machinery that already rejects heterogeneous arrays) will
report a compile-time error when a game file assigns a single value to a field
already established as an array. For example, if `.syn` is declared `[@idi]`,
writing `.syn: @idi` later is a parse-time error (message in the style of the
heterogeneous-array rejection), rather than a silent misread. The check follows
the inheritance chain (a field declared in `room` and overridden in `kitchen`)
and only fires when the field was *actually* declared with an array, not when it
is merely inherited or absent. This keeps the language's static, homogeneous,
value-inferred type model intact and defers nothing to a hidden runtime rule.

**Explicit escape hatch: `arr(x)`.** For an author who cannot always know
at edit time whether a field holds one value or an array, the built-in
`arr(x)` coerces explicitly and predictably at the point of reading:

- if `x` is already an array, it is returned unchanged;
- if `x` is `none`, it is returned unchanged (an undeclared optional field stays
  `none` — detect it with `if arr(.f) == none`, and `for x in
  arr(.f)` safely iterates zero times);
- otherwise a one-element array `[x]` is returned, typed with `x`'s kind.

Because it is an explicit call — `arr(.syn)` — it carries the author's
intent in the source and introduces none of the ambiguity above (`for x in
arr(.syn)` is a loop over one element; `for x in .syn` keeps its normal
meaning depending on `x`'s type). The write/declaration side stays strict:
declaring a single value where an array field was already established is still a
parse-time error. `arr` only widens reads that opt in.

### String operations

- String operations are **methods on the string** (as with arrays), used for
  authoring output and general logic (no character-level analysis):
  - `s.startsWith(prefix)` — whether `s` starts with `prefix`;
  - `s.endsWith(suffix)` — whether `s` ends with `suffix`;
  - `s.contains(sub)` — whether `s` contains `sub`;
  - `s.split(sep)` — an array of substrings;
  - `arr.join(sep)` — a string from an array joined by `sep` (a method on the
    array, not the string).
- String concatenation via `+`.

---

## 3. Objects, fields, inheritance

- `room:` — declares object `room` inheriting from **no one** (the root/base
  object; the empty parent list means "does not inherit from anything").

  Note: an earlier form `room: *` is replaced by bare `room:`.
- `kitchen: room` — object `kitchen` inherits `room`: it can refer to parent
  fields or override them (if explicitly declared).
- **Multiple inheritance**: a comma-separated list of parents, e.g.
  `box: item, container`. Fields are resolved **left-to-right** through the full
  parent list (walking each parent's own ancestors). If several parents define the
  same field, the **leftmost** one wins.
- **Diamond inheritance is allowed.** Two parents may share a common ancestor
  (transitively, at any depth). `vase: glass, fragile` is fine even when both
  `glass` and `fragile` inherit a common `thing`. Field resolution still follows
  the left-to-right rule above: the leftmost parent's winning value (including a
  value found on their shared ancestor) takes precedence. Only **cycles** are
  rejected — a parent must not be reachable from itself (`A: B`, `B: A`).
- **Inheritance is a reference, not a copy.** The child references the parent
  object. Non-overridden parent fields are read live: changing `room.foo` after
  `kitchen` is declared is visible at `kitchen.foo`.
- Resolution walks up the parent chain(s); inheritance cycles are disallowed and
  detected (for example `A: B`, `B: A`).
- **Reading a field that does not exist returns `none`, not an error.** This holds
  uniformly for `.field`, `obj["field"]`, `get(obj, "field")`, and dictionary-key
  access — on objects (through inheritance) and on plain dictionaries alike. It is
  the recommended way to probe for an optional field (`if .n != none { ... }`)
  instead of the `contains(obj, key)` existence check. Two cases remain errors:
  addressing an object by a name that does not exist (a dangling reference), and
  indexing an array/slice out of bounds — neither is a "missing key".
- **Reading a field of the value `none` returns `none`, not an error.** Chained
  optional reads are therefore safe: `none.name`, `none.a.b.c`, and a hook
  parameter that may be absent (`verb.fast` when no verb matched) all yield
  `none` rather than failing. So a guard like `if not verb.fast { ... }` works
  even when `verb` is `none`.
- Fields are declared with relative dot-notation `.name`, `.desc`. A new object
  ends with a line break.
- **Detached qualified fields are forbidden.** Writing a field to an existing
  object by qualifying it in the key (`kitchen.desc: ...`) is no longer valid in
  the declarative data layer: a field must be declared with a leading `.field:`
  beneath its object's declaration. To change an already-declared object or
  field, use the `!` override operator below. (This removes the grammar's only
  ambiguity between an object declaration and a field write.)
- **References to other objects in the data layer are written with a leading
  `@`.** A bare `cellar` would be ambiguous — it could be the string `"cellar"` or
  a reference to the object `cellar`. Prefixing the name with `@` makes the
  reference explicit and unambiguous: `kitchen.n: @cellar`. `@name` is only
  meaningful in the declarative data layer (a field value referring to an object);
  snippets and expressions continue to use plain names.
- **`@` is also accepted, and ignored, in a parent list.** `attic: room` and
  `attic: @room` are equivalent: the `@` signals that `room` is an object
  reference even where there is no ambiguity. This is a convenience for
  consistency with the `@`-reference syntax in field values.

### Overriding stdlib objects and fields — the `!` operator

A game ships as the standard library plus the author's objects, all parsed into
one shared name space. To change or extend stdlib behaviour without editing the
library (which lets the game keep its own stdlib version and upgrade it
independently), a declaration beginning with `!` redefines something that has
already been declared. There are three forms:

- `!room:` — **merges into** an existing object `room`: its parents and any
  fields not listed below are kept, and the following `.field:` lines replace
  the listed fields (capturing each previous directly-declared value as a
  shadow for `super()`, see below). Because the merge keeps parents, a parent
  list is not allowed here; a bare `!room:` block is the main form.
- `!!room:` — **replaces** an existing object `room` wholesale (the old meaning
  of `!room:`): its parents and own fields are reset, and the following
  `.field:` lines rebuild its body. A parent list may follow (`!!room: game`);
  a bare `!!room:` leaves the object parentless. Only this form changes the
  object's parents.
- `!take.do: ...` — **replaces a single field** of an existing object (the
  dotted path may descend through nested dictionaries: `!obj.a.b: ...`). This is
  sugar for a one-field `!obj:` block.

- **Overriding an object or field that has not been declared is an error**, so a
  `!` must follow the declaration it overrides (stdlib is parsed before the game
  in `grifec`). Merging into an undeclared object is therefore rejected — the
  object must exist first.
- **A target may be overridden only once.** Because the order in which files are
  parsed is otherwise not declared, a repeated `!` on the same object
  (`!room:` twice) or the same field (`!take.do:` twice) is an error.

### Overriding and `super()`

When an object's field is overridden — by `!obj.field:`, or by re-declaring a
field that the object already owned inside a `!obj:` merge block — and the
object had that field of its own, the previous directly-declared value is
captured as a **shadow** on the object. A `super()` call in the overriding body
re-dispatches to this shadow — the original behaviour — instead of recursing;
the receiver and the original arguments are preserved. If the object had no
field of that name of its own (the field was inherited, or is brand new), no
shadow is captured and `super()` falls through to the nearest ancestor that
defines it, as usual. A `!!obj:` full replace clears any captured shadows. See
"Method dispatch and `super()`" (§7) for the dispatch details.

---

## 4. Snippets (the block code layer)

- A snippet is embedded code inside a field's string value:
  `A cosy room. There are { .knives + .forks } utensils here.`
- A snippet is evaluated **lazily** — when the field is read, not at
  parse/load time.
- A snippet's result is the value of the last evaluated expression, returned as
  its string representation.
- A snippet may be **multiline** — then its body is wrapped in `{ ... }`.
- A semicolon `;` separates commands within one line; a newline also separates
  commands. `;` is optional when a newline is present (in the spirit of Go).

### Multiline strings and escaping

- If a string spans more than one line, it **must** be quoted — in both layers.
  An unquoted multiline value in the declarative layer cannot be parsed reliably,
  because an EOL would otherwise terminate the field. So any string containing an
  EOL forces the quoted form.
- A quoted string is read **up to the closing quote** — the first unescaped
  quote of the same character; a `\"`/`\'` inside the string is a literal quote
  (content) and does not close it, so a string may contain quoted phrases.
- By default a multi-line string is **raw**: physical EOLs, blank lines and the
  indentation of continuation lines are preserved verbatim. This suits code and
  free-form text (e.g. a help screen) that should keep its literal layout.
- Prefix the opening quote with `m` (`m"..."`) for the **multistring** mode:
  physical EOLs are folded — a single EOL becomes a **space** and a blank line
  (two consecutive EOLs) becomes a **single EOL**, with surrounding whitespace
  trimmed. This keeps soft-wrapped prose readable as a flowing paragraph while
  allowing explicit paragraph breaks, and is the right tool for long narrative
  descriptions.
- The backslash `\` provides C-style escaping inside strings. An escaped
  `\{` is a literal brace, **not** the start of a snippet, so you can write text
  that contains a real `{`. For example `"Hello \{ not \}"` renders as
  `Hello { not }`.
- **Recognized escapes** are: `\\` (backslash), `\"` (quote), `\'` (alternate
  quote), `\n` (newline), and `\{` / `\}` (literal braces). The set may grow
  later.
- **An unrecognized escape drops the backslash**: `\x` renders as `x`. Combined,
  this gives clean newline handling (write a real `\n` for a hard line break) and
  a way to include literal braces without starting a snippet.

### String interpolation and interchangeable quotes

- Both `"` and `'` delimit quoted strings **interchangeably** — in the code
  layer they are equivalent, and either may be used. The matching close quote is
  the same character as the opener; the other character needs no escaping.
  The purpose of the alternate quote is to resolve delimiter conflicts inside
  interpolation, e.g. `"{exits.join(', ')}"` (rather than escaping the inner
  quotes).
- The **data layer** treats `'...'` as a quoted string exactly like `"..."`,
  so an unquoted apostrophe is no longer data: `desc: 'Работа огрубила кожу.'`
  parses as the string `Работа огрубила кожу.` (the outer `'` are dropped), and
  `\"`/`\'` are the escape forms. An apostrophe inside a double-quoted string
  (and vice versa) stays literal, matching the code-layer rule. This also makes
  the parser's quote tracking (continuation lines, comment stripping, function
  and array splitting) treat both delimiters uniformly.
- A **quoted string** at the data layer interpolates an unescaped `{ ... }`
  snippet exactly like an unquoted template: `desc: 'Остался {.n} обрубок'`
  has the block evaluated lazily and spliced in. A `\{`/`\}` stays a literal
  brace (so `"Use \{ these \} literally."` reads `Use { these } literally.`), and
  the head noun self-reference `.` inside such a block refers to the owning
  object, exactly as in an unquoted template.
- In the **code layer**, a quoted string may contain `{ ... }` interpolation:
  the embedded expression is evaluated in the current scope and its string form
  is spliced into the literal text, e.g. `"Выходы: {exits.join(', ')}"`. This is
  the imperative-code counterpart of the data layer's lazy template.
- An interpolation splices the expression's **string form** — the same rendering
  as the `str()` builtin. In particular, an object reference stringifies to its
  **identifier (object id)**, so `"kitchen id is {kitchen}"` renders
  `kitchen id is kitchen`. This also holds for `str(obj)` and for an object
  inside an array/dict during string rendering.
- An interpolation may nest quoted strings and further `{ ... }` blocks
  (including further interpolated strings); nesting is bounded by the same
  safety ceiling as blocks.

### Nested strings within snippets

- A string literal inside a snippet may itself contain code: a snippet can
  contain strings, and those strings can contain further `{ ... }` snippets,
  e.g. `kitchen.desc: The kitchen description { a:="hello{1}"; b:="world{2}"}`.
- This nesting is supported recursively (it falls out naturally of a stack-based
  parser that treats `{` inside string literals recursively).
- No artificial shallow limit is imposed, but a **nesting depth guard** is kept
  to protect against stack overflow from malformed or malicious files. One or two
  levels of nesting is the practical need; the guard is just a safety ceiling.

---

## 5. Object access inside a snippet

- A snippet has access to:
  - object dictionaries (`kitchen.items`, `table.items`);
  - functions (built-in and user-defined);
  - all fields of the object in whose field the snippet appears.
- A bare `.` is **the object itself** in whose field the snippet is declared
  (for example `kitchen`, if the snippet lives in `kitchen.desc`). It is a value
  and may be passed as an argument or stored — e.g. a direction verb whose
  `.do` calls `go.do(.)` to hand itself to the movement verb. It evaluates to a
  reference to the base object at run time.
- A snippet is bound to a base object (`BaseObj`) so that `.` resolves correctly.
- Arrays support indexing `arr[0]`.

---

## 6. Scopes

- `{ }` is the base scope. Nested scopes may appear inside it:
  - `if (condition) { ... } else { ... }`;
  - `for x in y { ... }`;
  - `for condition { ... }`;
  - groups of commands.
- `for x in y` iterates with a single loop variable `x`:
  - `y` an **array** — `x` takes each element;
  - `y` a **dictionary** — `x` takes each key; read the value with the index
    syntax `y[x]` inside the loop;
  - `y` an **integer** — `x` runs from `0` to `y - 1` (e.g. `for x in 10 { ... }`
    repeats the body ten times with `x` = 0..9);
  - `y` **`none`** — an empty loop: the body runs zero times (an undeclared
    optional collection is safe to iterate).
- **`for condition { ... }` is the condition-controlled loop** (there is no
  separate `while`). The condition is evaluated first; if it is true the body
  runs, then the condition is re-checked — classic "while" semantics with the
  `for` keyword: `for x < 10 { ... }`.
- If an index is needed, declare a local counter manually and increment it in the
  loop body. There is deliberately no two-variable `for i, x in y` form: for
  dictionaries the value type would vary between iterations, complicating the
  implementation for little benefit.
- Loop control: `break` stops the loop; `continue` jumps to the next iteration.
- There is **no `switch`** statement — in the rare cases it would help, fall back
  to chained `if`/`else`.
- Local variables live only within the current scope.
- Executing a block creates a child environment (a chain of environments).
- `return` is available in functions and snippets. It is **not required at the
  end**: if execution falls off the end without an explicit `return`, the result
  is the value of the **last evaluated expression** — or, if the last statement
  is an assignment, the **last assigned value**. Returning an assigned value is
  only meaningful when the assignment target is an **object field**, which
  outlives the scope; assigning then discarding a local variable is pointless, so
  `a = a + b` followed by a trailing `a` is just written `a + b`. An explicit
  `return` may appear anywhere, e.g. as an early exit mid-function.
- Assignment has compound and increment/decrement forms, mirroring Go:
  - `+=`, `-=`, `*=`, `/=`: read the lvalue, apply the operator with the RHS,
    write the result back, and yield that result as the statement's value
    (`total += 3` adds 3 to `total`). The operator follows the same type rules
    and error messages as its binary form.
  - `++`, `--`: add or subtract one from an **integer** lvalue and store it back.
    Like Go, they are statements, not expressions — they return no value. The
    operand must be an integer; `++`/`--` on a non-int lvalue is a runtime error.
  - Compound and `++`/`--` accept any lvalue: a local (`n++`), a current-object
    field (`.turn++`), a qualified field (`ship.hold -= 1`) or an indexed target
    (`arr[i]++`). A `.field` written as a bare name is **not** an implicit
    reference to the current object, so an increment must be spelled with the
    dot (`.turn++`), exactly like a plain `.field = ...` assignment.

### Booleans, comparisons, and logical operators

- A condition (`if`, `cond ? a : b`, a `for condition` loop) and the boolean
  operators use **uniform truthiness**: only `none` and the boolean `false` are
  falsy; every other value (numbers — including `0` —, strings — including `""` —,
  arrays, dictionaries, references, functions, templates, `true`) is truthy. So
  an undeclared optional field reads as `false`, and any value that "holds
  something" reads as `true`. This is a deliberate, simple rule for optional
  fields; there is no special-casing of "empty" containers or zero.
- Comparison operators: `<`, `>`, `<=`, `>=`, `==`, `!=`. They compare numbers,
  strings, and booleans by value.
- `==`/`!=` on dictionaries and arrays is **by reference**: two values are equal
  only if they are the same object/array (e.g. `clone(a) == a` is false). For deep
  comparison use the built-in `deep_equals(a, b)`.
- The **`in`** operator tests membership: `x in arr` is `true` if the array
  contains an element equal to `x` (reference equality, like `==`); `"key" in
  dict` / `"key" in obj` is `true` if the dictionary / object carries that key /
  field (own or inherited); `x in none` is `false` (an undeclared optional
  collection is empty). A lone **non-array** value on the right of `in` is
  treated as a **one-element array**: `x in v` is `"x == v"` (so `x in singleRef`
  / `x in singleInt` behave like `x in [singleRef]` / `x in [singleInt]`). The
  one exception is `"key" in obj`, which stays a field check. This frees authors
  to declare a collection as a bare single value (`player.inv: @finger`) and
  still test membership with `in`, matching the §5 single-or-array convention.
  Its negation is the **`not in`** operator: `x not in coll` is exactly `not (x
  in coll)`, and both have the **same precedence** (comparison level). Examples:
  `if what in player.inv { ... }`, `if "desc" in kitchen { ... }`,
  `if 9 not in kitchen.stock { ... }`.
- Collection-mutation methods (**`append`**, **`insertAt`**, **`remove`**,
  **`removeAt`**) follow the same single-value convention: applied to a lone
  non-array receiver, the value is wrapped in a one-element array, the mutation
  runs, and the result is **written back to the receiver's lvalue**. A field
  declared as `.inv: @ref` is thus promoted to an array on its first mutation
  (`inv.append(x)` / `inv.remove(x)` become meaningful and persist), consistent
  with the `in` single-value handling and the §5 uniform-collection convention.
  A receiver that is already an array mutates in place as before.
- Logical operators: **only** `and`, `or`, `not` (word forms). The symbolic `&&`
  and `||` are **not** part of the language — the word forms are friendlier to
  authors without a programming background.
- **Operator precedence**, from tightest to loosest:
  1. arithmetic / unary minus (`+ - * / %`, `-x`);
  2. comparisons and membership (`< > <= >= == != in`), plus `not in`;
  3. `not`;
  4. `and`;
  5. `or`;
  6. the **ternary** `cond ? a : b` (loosest). So `len(actors) > 5 ? "crowded" : "walkable"`
     reads as `(len(actors) > 5) ? "crowded" : "walkable"`. `not a == b` reads as
     `not (a == b)` (not binds looser than comparisons).

### Local variables: `=` declares-or-assigns

The code layer uses **one** assignment operator, `=`, in Python style: assigning
to a name creates the binding if it is new and mutates it if it already exists.
The dot is the sole discriminator between the two namespaces: a bare name is a
local variable, a dotted name is an object-dictionary field. A field write
(`.total = value`, `obj.total = value`, `obj["k"] = value`) creates the field if
it is absent and mutates it if it already exists.

| Form | Meaning |
|------|---------|
| `total = value` | declares a new local variable, or mutates an existing one, in the current scope |
| `.total = value` | creates/mutates a field on the current object-dictionary — identical to `set(obj, "total", value)` (object-relative) |
| `obj.total = value` | creates/mutates a field on the named object-dictionary |
| `obj["k"] = value` / `arr[i] = value` | creates/mutates a dictionary slot or array element |

- **A *global* name (a declared object or function) cannot be reassigned a
  value**, because only object fields may be assigned. `kitchen = 10` is an
  error ("only its fields can be assigned"); the correct form is
  `kitchen.knives = 10`. The static checker rejects this when the name is
  statically known; the runtime guard covers the dynamic case too.
- A local binding always shadows a global name of the same spelling.
- Object dictionaries are dynamic, so a field write that finds an existing field
  simply updates it; there is no "already declared" collision for fields.

---

## 7. Functions

- Syntax: `name: arg1, arg2 => expression`.
- `=>` is purely a syntactic **separator** between the function's arguments and
  its body, with no closure semantics.
- The body may be short (`=> a + b`) or block-style (`{ ... }` for multiline).
- A function is a lazy value: parsed at load time, evaluated on call.
- Calling a function creates an environment containing only its parameters.
- **Closures are not implemented** and are out of scope: a function ignores the
  scope where it was declared and sees only its own parameters (plus the global
  surface). This keeps semantics simple and avoids implicit captures.
- Note on `questions.md`: closures were once "deferred", but the decision is now
  firm — they are simply **not planned**.

### Method dispatch and `super()`

- A `=>` function stored in an object field and invoked as a method
  (`obj.m(...)`, `.m(...)`, or `dict["m"](...)`) carries a **method context**: the
  receiver object (the one `.` resolves against) and the field name.
- **A non-function field can also be called with `()`**: the call simply yields
  the field's literal value. So `kitchen.title()` where `.title = "Кухня"` returns
  the string `"Кухня"`. This lets a snippet treat a field uniformly whether it is
  a literal or a `=>` function; use `is_function(field)` to distinguish them when
  it matters. The same holds for `super()` and dict/`obj.method()` calls.
- Inside such a body, `super()` re-dispatches the **same method name one step up
  the receiver's inheritance chain** — on the nearest ancestor that defines the
  field. This is the override/reuse companion to reference-inheritance: an
  inheritor's override can call `super()` to run the ancestor's body instead of
  copying its code.
  ```grife
  game:
  .after_turn: verb => { debug("base"); "base" }
  !game:
  .after_turn: verb => { super(); "extended" }
  ```
- The ancestor body runs with the **inheritor as the receiver** (`base`), so a
  relative read such as `.turn` inside the parent body still resolves on the
  overriding object, not on the ancestor where the body is declared.
- Argument passing:
  - a **bare `super()`** forwards the method's original arguments to the ancestor;
  - `super(a, b)` passes the given arguments instead.
- `super()` outside any method context (e.g. in a top-level function or a plain
  template) is a runtime error, as is a `super()` whose ancestor chain defines no
  such method.
- **Overridden fields extend `super()` with a shadow.** When a field is
  overridden in place with `!obj.field:` and the object already owned that field,
  the previous directly-declared value is captured as a shadow on the object.
  `super()` from the overriding body re-dispatches to **that shadow** (the
  original value) before considering the ancestor chain, so an override can
  extend the original behaviour rather than re-implementing it:
  ```grife
  take: verb
  .do: what, from => { ... original ... }
  !take.do: what, from => { ... extended ...; super() }
  ```
  The shadow runs with the same receiver and forwarded arguments; a `super()`
  from *inside the shadow body* itself falls through to the ancestor chain (the
  shadow is a single captured leaf, never a second dispatch point). When the
  field was inherited or is brand new — no direct value to capture — `super()`
  proceeds to the ancestor walk exactly as before.
- The executor runs verb `do`s, the `game` hooks, and any field function
  through this method context, so all of them may use `super()`.

---

## 8. Built-in functions and the namespace

- Built-in functions (`len`, `sum`, `clone`, future `pow`, etc.) follow a
  resolution-priority rule and **may be shadowed** by user objects/functions.
- `clone(obj)` — a built-in that creates a **new object instance** of a world
  object (see §8.6 for the full semantics). It allocates a fresh object in the
  state under a generated ID, copies the source's **own** fields, and keeps the
  source's **parent** chain by reference, returning a reference to the new
  object. `deep_clone(obj)` instead takes a fully independent snapshot: it
  resolves the merged field map (inherited fields included) and drops all
  parents.
- `exit()` — requests the game to end after the current command finishes. The
  interpreter records the request (surfaced to the executor, which sets its
  result's exit flag); the player then stops the loop. It yields no value.
  Because `exit` is a shadowable name, an author who also has an object called
  `exit` calls the built-in as `builtin.exit()` (the standard library's exit
  verb does exactly this).
- `error(msg)` — signals a **runtime/logic error** in the script, e.g. when a
  field the author expected to be filled is missing. Unlike an engine-level
  runtime error it does **not** abort evaluation: it records the message
  (keeping the **first** call's text if `error()` is invoked several times in
  one evaluate run) and, when the run completes, returns it as a non-nil error
  so the executor surfaces it (`Result.Err`) and the author can fix the game
  logic. It yields no value. Like `exit`, `error` is a shadowable name callable
  as `builtin.error(...)`.

### Visibility of built-ins across layers

- **Built-ins are only callable inside snippets (code layer).** They cannot be
  called in the declarative data layer — there, fields describe data and code runs
  lazily on read.
- A built-in name cannot be declared as an object in the data layer; however the
  user may **introduce their own name** (e.g. an object or function `copy`) that
  resolves to the user entity and shadows `clone` — but only if the user named
  their entity `clone`; then a targeted escape hatch gives `builtin.clone(...)`.
- A typical use inside a snippet: `room.copy = clone(room)` — the field `copy`
  in `room` holds a new instance created at the moment the snippet is evaluated;
  later changes to `room`'s own fields do not affect it, but changes to a shared
  parent (via inheritance) do.
- A user function-copy without built-in shadowing is possible, e.g.
  `snapshot: obj => clone(obj)` — a wrapper over the built-in.
- Name resolution priority rule:
  1. code-local variable (parameter, in-scope assignment);
  2. user object / function (shadows the built-in);
  3. built-in function by name;
  4. explicit access through the `builtin.*` namespace (shadow escape).
- **Decision: do not introduce a `_`-prefix** for built-ins. A prefix harms the
  readability of all standard calls for the sake of a rare name-collision edge case.
- A collision (e.g. object `pow` vs a new built-in `pow`) is resolved surgically
  with the explicit qualification `builtin.pow(...)` only where needed.

---

## 8.4 Named constants

- A **named constant** is a compile-time value declared once at the top level of
  a file and used by name, so code never repeats a literal by hand. The declared
  form is `NAME = value` as its own line (between object/hook declarations):
  ```grife
  VIN = vin
  ...
  obj.rn(VIN)
  ```
- **Storage.** Constants live in their **own namespace** on the state,
  `State.ConstantMap map[string]*Value`, parallel to `ObjectMap` and
  `FunctionMap`. They are stored as ready `*model.Value` literals (not code, not
  lazy), are serialized through gob, and are printed in the state dump as
  `const NAME = <value>`.
- **Allowed values are simple literals only**: `none`, `int`, `float`, `bool`
  and `string`. A value that is not simply a literal — a reference (`@obj`, so an
  object is never "baked in"), an array, a dictionary, a lazy `{ ... }` template
  or a `=>` function — is rejected at parse time with a clear message. The
  right-hand side is parsed by the same value inference as a field value, so an
  unquoted `rod` is the string `"rod"`.
- **Resolution in the code layer.** A bare name looks up a constant after a
  local variable, a global object and a top-level function, and before a
  builtin. So `obj.rn(VIN)` passes the constant's string value to `rn`.
  Priority: local > object > function > constant > builtin (constants and
  objects/functions may share a name; the priority decides which wins).
- **Immutability.** A constant cannot be re-declared in the data layer
  (duplicate `NAME = value` is a parse error). It is never a mutable field and
  not a callable. As with any global name, a code-local variable may shadow it.
- **Rationale.** The motivating use is the Russian case codes: instead of
  sprinkling `"vin"` string literals through verbs/names, stdru defines
  `VIN = vin` etc. once and references the constant, so a typo breaks at
  the single declaration rather than silently at a call site.
- **Naming.** Any valid identifier parses, but by convention constants are
  spelled in **`UPPER_CASE`** so they are visually distinct from `snake_case`
  object/field ids and from local variables. A multiword constant joins words
  with `_` (e.g. `MAX_ITEMS`); the Russian case codes are the short room
  `IM`, `ROD`, `DAT`, `VIN`, `TV`, `PR`.

---

## 8.5 Object dictionaries, reflection, and state mutation

### One type: object = dictionary

- There is **no separate `map` type**. Objects are dictionaries, and the same
  type is used for world data, nested data, and dynamic containers. A dynamic
  access way is **in addition to** the static `.field` syntax, not a replacement.

### Reflection built-ins (dynamic access)

- Reflection is useful for cases beyond simple features like string rendering.
  These are used only where needed; ordinary `.field` access remains the norm:
  - `get(obj, "field")` — read a field by its string name;
  - `set(obj, "field", value)` — write a field by its string name;
  - `keys(obj)` — the full list of fields of an object;
  - `contains(obj, "field")` — whether the object has a field;
  - `object` — keyword allocating a fresh, empty **world object** in the state
    under a generated ID (see §8.6).
- **Index-access syntax is supported**: `obj["key"]` is sugar over
  `get(obj, "key")`. This lets nested/repeated store lookups read naturally.
- String-named access is **not checked at parse time** — an unknown key is not a
  parse error: it reads as `none` at runtime (see §3), so probing for an optional
  key is `if obj["k"] != none { ... }`.

### Where state mutation is allowed

- **Lazy snippets (`{ ... }`) are read-only.** A snippet evaluated while reading
  a field **must not modify the state** — including via `set()`, `obj["k"] = v`,
  or `.field: value` / `.field = value`. This avoids cascading surprises during
  lazy recomputation. Writing to an object from a lazy context (through any form)
  is a **static parse error**.
- **Explicit `=>` functions may modify the state.** A verb/action is an explicit
  function that the executor applies to an object, running author-defined code from
  a field. That code is **not lazy** (an explicit function), so it is allowed to
  mutate the state — e.g. moving a knife from the table into the player's
  inventory. `.field: value` creating a new field is legal here.
- Reading in a lazy snippet and mutating in an explicit function is the intended
  split: the rendered world is read-only on demand; actions change it on demand.

### 8.6 Dynamic object creation

World objects can be created at runtime (not only declared at parse time), giving
natural support for countable items (e.g. ammunition, food, coins) where each
instance is a distinct, addressable object.

- **`object`** — allocates a brand-new, empty world object in the state and
  returns a reference to it. It can then be populated via `set(obj, ...)`,
  `obj["k"] = v`, or (through a ref) field writes, and stored in another
  object's field.
- **`clone(obj)` / `deep_clone(obj)`** — create a new world object that is an
  instance of `obj`:
  - `clone(obj)` copies `obj`'s **own** fields and keeps **`obj`'s parent chain**
    by reference. The new instance inherits the source's *parents*, **not** the
    source itself — e.g. `clone(ammo)` (where `ammo: item`) inherits `item`.
    Because inheritance stays a link, later edits to the source's own fields do
    not affect existing instances, but edits to a shared parent (via inheritance)
    do. The source is never mutated.
  - `deep_clone(obj)` is a fully independent snapshot: it resolves the merged
    field map (inherited fields included) and drops all parents, breaking the
    inheritance chain entirely. Later edits to the source — own or inherited —
    do not leak into it.
  - Cloning a **non-object** value (arrays, strings, numbers, ...) is a plain
    value deep-copy and creates no object.
- **IDs are generated deterministically**: `base` + next-free N. `object` yields
  `object1`, `object2`, ...; `clone(ammo)` yields `ammo1`, `ammo2`, ... The base
  for a clone is the source's object ID. N is the smallest positive integer
  whose `baseN` is not already an object ID, so generated IDs never collide with
  each other **or** with a declared object that happens to be named `ammo1`. The
  scheme is deterministic and survives save/load — there is no separate counter
  field; lookup scans the `State.ObjectMap`, so after a round-trip new instances
  continue from the next free N.
- **Object creation is a state mutation.** Like any state write it is forbidden
  in a lazy (read-only) snippet — `object`, `clone(obj)`, and `deep_clone(obj)`
  where `obj` is a world object are rejected in `{ ... }` templates (a static
  parse error and a runtime guard). Cloning a plain value stays allowed
  anywhere. Creation happens inside explicit `=>` functions.
- Instances behave like any other object: they are addressable by their ID
  (so `str(instance)` renders the ID and `inherits(proto)` reflects their parent
  chain), and their names can be read for grouping (e.g. "5 патронов" from the
  shared `.name` while distinguishing the instances by their distinct refs).

---

## 9. Snippet storage in the state

- Snippets are not evaluated at load time and are not stored as raw text.
- They are stored as **snippet objects** (parsed AST + base-object binding +
  a source position for diagnostics). The full mapping back to the source text is
  part of the state's **optional debug info** (see section 11) and can be dropped
  for release builds.
- A single string field may contain several snippets — addressed by index
  (for example, in the service key `__code.kitchen.desc[0]`).
- A service field of the root object/state is used to keep unevaluated code
  separate from the data.

---

## 10. Parser and AST (no third-party generator)

- For this scale the parser is written by hand (recursive descent + Pratt for
  operator precedence), without generators (ANTLR, goyacc, PEG). The grammar is
  C-like and needs fine precedence control, which generators handle worse.
- **The AST is custom** — tailored to dictionary + block-scope + lazy-snippet
  semantics. Off-the-shelf AST libraries do not fit.
- The only place with real precedence logic is snippet expressions:
  arithmetic `+ - * / %`, indexing `[]`, calls `()`, binary comparisons, and
  logic `and or not`.
- The interpreter is tree-walking, with an environment stack and lazy evaluation.
- Error diagnostics carry a position (source file + line + column) and the
  snippet path (`kitchen.desc`) to point at the source within a large grife file.
- **Parse errors are printed Rust-style.** A message is followed by the offending
  source line and, beneath it, a blank line of `^` characters covering the token
  or identifier that caused the error. The **file name**, **line** and **column**
  are shown so the error can be located across multiple `.grife` files:

  ```
  error: unterminated string literal
    --> examples/kitchen.grife:9:15
    9 | kitchen.desc: "A cosy room
      |               ^^^^^^^^^^^^^
  ```

  The caret run spans exactly the offending token, and the margin shows the file
  name plus `line:column`. Position data is recorded in the AST so this can be
  reproduced from any saved state that kept it.

---

## 11. Project structure

The engine is split into distinct components along a pipeline:

1. **Parser** — reads one or more grife files (passed explicitly to the binary;
   no complex import system for now) and builds in-memory structures: the initial
   game state. The resulting state must be printable in a human-readable form.
2. **State (runtime)** — the game memory: object dictionaries plus pre-parsed
   snippets (kept alongside the data via `__code`). Exposes a public API for
   reading and inspecting objects. The state also carries **optional debug
   information**: the list of source files with their contents, and, for each
   snippet, a mapping back to its source text (a position into the source file).
   This debug data lets runtime errors point at the exact source; it is only
   needed for development and can be omitted from a release build (see
   "Runtime error traces" below).
3. **Interpreter** — takes the whole state and a code fragment, returns the
   execution result plus all side effects (state modifications). Code is
   pre-parsed and kept in memory as AST structures.
4. **Debug and diagnostics tooling** — a cross-cutting concern covering stages
   1–3: parse diagnostics (file : line : position : source line : reason),
   readable state dump, and the `debug()` built-in.
5. **Executor** — analyses a **single** user's command (see 11.5): tokenizes it,
   finds the verb and objects, and invokes the verb's `do` function (written in
   grife), returning the result text, the debug output, and an error. It is a
   **per-command, stateless analysis step** — it does **not** own the game loop,
   which belongs to the player. Game mechanics beyond `do` (verbs, world model)
   live in grife on top of the interpreter.
6. **Player** — an executable (its own `main`, under `cmd/`) that plays the game.
   It **owns the game loop**: reads a state file (GOB), validates it, reads each
   input line and passes it **verbatim** to the executor, then routes the result
   to the user — normal output to stdout, debug lines to stdout (with `-v`),
   and command/runtime errors to stdout as `[ERROR]` lines (dark red on a
   terminal), with no separate stderr stream. It stops when a result asks it to
   end (the executed verb called the `exit` builtin).
   The console player is `cmd/congrife`; a web player would be another `cmd/`.
7. **Serializer** — converts a `State` to/from GOB bytes in memory. It does **no**
   file I/O; where the bytes are stored (file, database, network) is the player's
   decision. The state is encoded directly: its object/function maps are
   exported fields (so no mirror "DTO" struct is kept), and the code-layer ASTs
   that live behind the `Expr`/`Stmt` interfaces are gob-registered up front so
   they encode on the wire. A serialized state is self-contained — decoding
   reproduces an equivalent, playable state including parsed snippets and `=>`
   bodies. A declarative template field stores its owning object in `Value.Base`
   (a pointer back, §5), which would make the graph cyclic and ungob-able; the
   serializer nils those pointers for the wire and restores each owner (from the
   object that declares the field) on decode, so the round-trip is lossless.
8. **Builtin** — implementations of the built-in functions exported to grife.
9. **grifec** — the grife compiler: a `cmd/grifec` executable that turns `.grife`
   sources into a release `.grifegm` game (a GOB-serialized state). It parses the sources, then runs the same
   game validation the executor performs when a game starts (so a game that would
   break at runtime is rejected at build time), and finally writes the
   serialized state to a file. It also writes a **game manifest**: the game's
   metadata (`title`/`author`/`extra`) as a `.json` file next to the game
   (`game.grifegm` → `game.json`), so a game can be listed and described without
   loading the whole state. It is the release-time gate between the author's
   sources and a shipped game. grifec additionally enforces a **game contract**:
   the state must define a `game` object — the gameplay object (see
   `executor.GameObject`). The manifest is read from that object (the stdlib's
   `game`, customised via `!game:`), so overridden metadata lands in it; the
   executor itself is lenient and returns nil when a raw state has no `game`
   object at all.

### State API

- The state exposes a public API for reading and inspection, shared by both
  debugging output and the executor's object inspection:
  - `Lookup(path []string) (Value, error)` — resolve a dictionary path;
  - `Describe(obj)` — human-readable dump of an object for inspection.

### Interpreter: two kinds of errors, and side effects

- **Parse errors (AST construction)** — static; report `file:line:col`, the raw
  source line, and the cause, printed Rust-style with a `^^^^^^` caret run under
  the offending token and the **file name** + `line:column` in the margin (see
  section 10). The state is still being built at this stage.
- **Runtime errors** (index out of range, unknown name, non-numeric arithmetic,
  etc.) — dynamic; arise during lazy evaluation at field-read time. Because of
  laziness, a snippet may parse correctly yet fail at runtime, so a runtime error
  must carry a **trace**: which snippet (`kitchen.desc`) and through which path
  (`table.items[3]`) the failure was reached.
- The snippet trace carries the snippet's position in its source file (recorded
  when the snippet is parsed), so a runtime error can be printed with the same
  caret-under-token style as parse errors — pointing at the exact expression that
  failed. This relies on the **debug info** carried in the state (source-file
  list + snippet→source mapping). It is optional: a **release build of a game can
  omit this debug info**, trading precise runtime error locations for a smaller
  serialized state. When the info is absent, runtime errors still report the
  snippet path (`kitchen.desc` -> `table.items[3]`), just without a source
  excerpt.
- **Implementation of the source excerpt.** The state carries the optional debug
  info as `State.Sources map[string][]string` — the original lines of every
  parsed file, keyed by the file name handed to `AddFile`. The parser fills it in
  during `Finalize` (from the lines it already retains); the serializer ships it
  through gob. Rendering is shared: `model.RenderSourceBlock` draws the
  `--> file:line:col` margin, the source line, and the `^` caret run, and is used
  by both parse errors (`parser.renderError`) and runtime errors
  (`model.RenderError`, called by the player with the deserialized state). Both
  degrade to the plain one-line message when the position or source line is
  unavailable. So the runtime trace and the source excerpt are independent: the
  former always renders (it is a plain string on the error), the latter only when
  `Sources` is present.
- **Position base for code bodies.** A snippet/`=>` body is parsed into an AST
  with a base `file:line`. Naively using the recorded position of the opening `{`
  points every body line one low when the brace ends its own line (the leading
  newline is stripped when the body text is extracted). The parser instead
  computes the true base from the retained source lines / the raw body
  (`snippetBasePos` / `codeBasePos`), so runtime diagnostics and code-layer parse
  errors report correct `file:line:col`.
- **Error payload.** A runtime error stores its flat one-line `msg` (owner trace
  + position + cause — returned unchanged by `Error()`), and separately the bare
  `cause`, the owner-path `trace` (`outer -> inner`), and the source `Pos`. The
  interpreter's `rtError` satisfies `model.PositionedError` (`Position()` +
  `Header()`), which the player detects via `errors.As` to render the Rust-style
  block; `Error()` stays byte-identical so flat consumers and tests are
  unaffected.
- **Side effects** need an explicit target: a mutating assignment must decide
  whether it writes to the active object context (a dictionary field) or to a
  code-local variable. Reading uses the same context that `.` resolves to.

### Code layer: the parser/interpreter boundary for errors

Building a snippet / `=>` body into an AST (`ParseProgram`, which fills
`Snippet.Ast` / `Function.BodyAst`) happens in the **parser**, alongside the
declarative layer. The question "is this a parse error or a runtime error?" for
code is answered by the *hybrid strictness* rule of §2 and §6 applied verbatim:
**static checks run where the referenced name/type is statically known, dynamic
checks run where it is only known at runtime.** Concretely, the parser reports as
errors only what it can prove from the AST alone:

- **Always static (parse-time) — the parser checks these when building the AST:**
  - Malformed structure: unbalanced brackets/parens, garbage after an
    expression, an expression that does not start a statement, an unexpected
    keyword in an expression, an unterminated string literal.
  - A statement that is not a valid control-flow or expression statement (an
    `if` without a body block, a stray `else`, a malformed `for` header, and so
    on).
  - A declaration/assignment whose target is not an lvalue (an `Ident`, a
    `FieldRef`, or a `Select`).
- **Static where the type is known** (operands are literals / locally-inferred
  bindings, per §2 hybrid strictness): mixed-type arithmetic in a binary op
  (`4 / 5.0`), `%` with a non-int operand, a mixed-type comparison (`4 < 4.5`),
  and an array literal / `a+b` / `a.append(x)` whose elements are provably
  heterogeneous. These mirror the declarative layer's static typing and are
  parse-time errors.
- **Runtime (interpreter) — never a parse error, always deferred:**
  - Anything reached by *string-named* or *computed* access and therefore not
    statically resolvable: `get`, `set`, `contains`, `obj[expr]` (index-access
    sugar over `get`), and any builtin/method name that only resolves at runtime.
  - Index out-of-range, a `none` dereference, an unknown object/dictionary key
    at read time (creating a field vs. updating an existing one is decided at
    runtime, see §6), non-numeric arithmetic on values whose type is unknown at
    parse time, and out-of-range slicing.

Because snippets are lazily evaluated at field-read time, an AST that *parses*
cleanly may still *fail* at runtime; a runtime error therefore carries the
snippet path (`kitchen.desc` -> `table.items[3]`), as required by "Interpreter:
two kinds of errors" below. The parser's job is to catch the static subset early,
not to fully type-check code ahead of execution.

### Output built-ins: `debug` and `print`

- `debug(string)` — a built-in that emits a message to wherever its concrete
  implementation decides (by default `stdout`). The engine core stays abstract:
  it only knows there is a `debug` built-in. This is a cross-cutting debugging
  facility, alongside diagnostics and the readable state dump. Debug lines are
  collected as a `[]string` separate from the result text, so the caller can
  route them (e.g. stdout only with `-v`).
- `print(string, ...)` — a built-in that appends to the **printed-output**
  `[]string`, also kept separately from the result text. Unlike `debug`, printed
  output is meant for the **player** (normal output), not diagnostics: the
  executor prepares it in front of the command's result text. `print` lets helper
  functions emit text without returning it as their value.
- **Implicit-print sugar for unassigned strings.** Any intermediate (non-final)
  statement that evaluates to a *string* and does not assign it anywhere is sugar
  for `print(...)`: it is appended to the printed-output buffer instead of being
  silently discarded. This covers a bare string literal, a call that returns a
  string (e.g. `look.do()` in a hook), and an `if`/block branch whose value is
  itself a bare string. It **never** fires for a value produced by an *assignment*
  (`x = "..."`, `.field = "..."`), because an assignment's value is consumed by
  the assignment — including when the assigned value surfaces through an `if` or
  block (`if c { x = "..." }` prints nothing). The
  **final** statement keeps its role as the implicit return value (so a final
  string is returned, not printed) — `=> { "intro"; doThings() }` prints `intro`
  and returns `doThings()`'s value. Printed lines are collected across nested
  function calls (a helper's prints propagate to its caller) and are placed in
  front of the command's result text by the executor.

**Sentence normalization of player-facing output.** Every text the player sees on
stdout — the command's result text plus all `print()`/bare-string output (and the
`on_start`/`before_turn`/`after_turn`/`unknown_verb`/`unknown_noun` hook texts,
which are player output too) — is passed through a single **sentence
normalizer** before being returned in `Result.Text`. The normalizer:

- capitalizes the first letter of each sentence;
- appends a trailing `.` when the text does not already end in sentence-ending
  punctuation.

A sentence is delimited by one of `.` `!` `?` `…`. A terminator only closes a
sentence when it is followed by whitespace (or is the final rune), so the pass
never splits an e-mail (`mail.ru`), a decimal (`3.5`) or an abbreviation
(`и т.д.`). Leading/trailing whitespace is trimmed. Because `.` alone (not `!`,
`?`) can appear mid-text and still not close a sentence unless a break follows,
the appended terminator is always `.`. Normalization applies **only** to the
player-facing text: `debug()` lines and errors (`Result.Debug`, `Result.Err`)
pass through untouched. The shipped stdlib already writes its output fully
capitalized and punctuated, so for real games the pass is mostly idempotent; it
mostly guards commands/aspects where the author's snippet returns a bare
lower-case fragment. Render/formatting markers (e.g. `<b>`, `<i>` in room
descriptions) are opaque to the pass: a tagged line whose start is not preceded
by a sentence terminator keeps the author's own capitalization.

---

## 11.5 Commands, verbs, and the command loop

> **Terminology: "executor", "player", "parser".** The **parser** is the component
> that reads the `.grife` files and builds the in-memory state; it is not needed
> afterwards. The **executor** (the renamed former "player" analysis component)
> analyses a user's command and runs it: it tokenizes input, finds the verb and
> objects, invokes the verb's `action`, and returns the result. The **player** is an
> executable (its own `main`, under `cmd/`) that drives a game: it reads a state
> file, calls the executor each turn, and renders the result. So "analysing the
> user's input" is the executor's job; running the loop and rendering is the
> player's. They are easy to confuse because the casual word "parsing" covers both
> reading files and analysing input.

A text game is driven by user commands. The **executor** owns the analysis of each
command — the cycle of tokenizing a command, finding its verb, and invoking the
verb's `action`. grife provides the action logic and the world model; it never sees
the raw command string.

> **Where does the loop live?** The **player** owns the game loop (the reading of
> input lines), not the executor. The executor is deliberately a **stateless,
> per-command step**: it takes one command line and returns `(result, debug,
> error)`. The player reads a line, hands it verbatim to the executor, routes the
> three outputs (result→stdout, debug→stdout with `-v`, error→stderr), and stops
> when the executed command requested an end (the `exit` builtin was called).
> This keeps the library reusable (a web player
> wants its own event-driven loop) and the executor free of I/O. (An earlier
> draft put `Run` inside the executor; it was moved to the player so the player
> feeds input *to* the executor rather than the other way round.)

### The executor's command handling

The current executor implements a deliberately **minimal** parsing model (the
morphology-driven design below is the long-term goal, not yet implemented):

1. **Whitespace compaction**: the command line is split into words — repeated
   spaces collapse, and leading/trailing space is trimmed. The first word is the
   **verb**, the rest are its arguments (subjects).
2. **Verb resolution**: the first word is looked up among the state's objects that
   inherit (transitively) from `verb`. A verb is matched by its `name` field or
   by any of its `syn` synonyms (see "Synonym aliases" below).
3. **Subject resolution**: each remaining word is looked up among **all** objects
   by `name`. (No conjunctions "and"/"и", no grammatical cases/prepositions yet.)
4. **Invoke the verb's `do`** function with the subject objects as arguments; the
   returned string is the result text. If that code calls the `exit` builtin, the
   result carries an exit request and the player stops the loop. There is no
   special "exit" command — ending the game is an ordinary verb like any other.

Each of these outcomes is returned as an ordinary value, not a fatal error, so the
player's loop can continue after a bad command: a command-level problem (unknown
verb, no such subject, no working `do`) or a runtime error is reported via
`error` (printed to stdout by the player, prefixed `[ERROR]` and dark red on a
terminal), while the verb's output text goes to stdout and
`debug()` lines are collected separately (printed output via `print()`/bare-string
sugar is joined into the text shown to the player).

So `action` is the **single point where a command reaches grife**. There is no
separate `output()` built-in: the string returned by `action` — plus any
`print()`/bare-string output — is what the executor returns for the player to
print. There is no `input()` built-in in grife either:
the executor handles text input and hands `action` ready-made arguments.

### Synonym aliases (`syn`)

A verb may offer alternative spellings for its name through an optional `syn`
field. It holds a single value or an array of values; each value is either a
string (a literal alias) or a reference to a helper object whose `name` is the
alias. A reference is used when the alias needs a helper object to carry it —
e.g. a noun that declines and therefore cannot live as a bare string — but for
verbs it is equally just shorthand: synonyms are themselves **not** verbs, they
are auxiliary objects that only carry an alternative name. The executor matches
a command verb against its `name` or any of its `syn` aliases:

```grife
go: verb
.name: идти
.syn: [иди, пойти]   # "идти", "иди", "пойти" all resolve to go

look: verb
.name: осм
.syn: @lookAround    # reference: uses lookAround.name

lookAround:          # helper object, NOT a verb
.name: осмотреться
```

### Tokenization and command parsing live in the executor

- Tokenization (splitting raw input, ignoring excess whitespace and punctuation,
  splitting several commands joined by "and"/"и") is done **in the executor**,
  not by grife.
- The executor uses the verb object's hint fields to validate syntax and find
  objects in the state by the tokens: determining the verb, prepositions, and
  objects (including adjectives, e.g. "silver key" vs "carved key").
- The executor resolves ambiguity: no match → "there is no key here"; several
  matches → "please specify: …" and the command is cancelled; a single match →
  proceed and, when needed, echo the clarification in parentheses before the
  action text.
- So grife does **not** need tokenization/string-splitting facilities for command
  parsing; strings are still used for composing output ("You take the " + x + ".").

### Verbs

- A **verb is an object** that must provide an `action` function and may carry any
  additional fields describing how it works, e.g. which kinds of world subjects it
  applies to and with which prepositions.
- `action` is written in grife so authors add their own verbs and modify the
  standard ones. It receives the world objects as arguments.
- Syntax hints come from the verb object's fields (expected prepositions, kind and
  number of objects). Example: "войти в дверь" uses the preposition "в"; "войти
  дверь" is invalid but may be corrected by the executor, reporting how the command
  was understood.

### Morphology (grammatical cases) — flexibly implemented in grife

- An object has a `name` by which the user addresses it. The **`name` itself is in
  the nominative case** — there is **no `name_im` field**; `name` *is* the
  nominative. To support the other grammatical cases, each declinable word may
  provide its case forms as ordinary fields using a `_case` suffix. The case
  abbreviations are `rod` (genitive), `dat` (dative), `vin` (accusative),
  `tv` (instrumental), `pr` (prepositional):
  `name` → `name_rod, name_dat, name_vin, name_tv, name_pr`.
- **A full name is an ordered list of word tokens.** Each token is its own grife
  object (class `word`) carrying its `.name` and the morphology it needs. An item
  declares its full name in display order in **`.name_format`** — an array of
  object references (analogous to the verb's `.template`, but **not** sharing its
  name so the two never collide). The **head noun is the item itself**, referenced
  by its own id where it belongs. A `word` object carries `.name` (its single
  token; **never contains spaces**), `.gender` (`"m"`/`"f"`/`"n"`), and
  `.fixed_case` (defaults falsy = the word **declines**; `true` renders it verbatim
  in every case and `on_compile` skips it). A single token must never contain a
  space, because the command parser matches tokens word-by-word — "чистого золота"
  cannot be one word, only two non-declinable words `чистого`, `золота`.

  ```grife
  silver: word
  .name: серебрянный
  .gender: m

  silverKey: item
  .name: ключ                # name is the nominative; no name_im
  .name_rod: ключа
  .name_vin: ключ
  .name_dat: ключу
  .name_tv: ключом
  .name_pr: ключе
  .name_format: [@silver, @silverKey]   # the item itself is the head noun

  # "ключ великана" — a fixed (non-declinable) genitive attribute:
  of_giant: word
  .name: великана
  .fixed_case: true
  ```

- **`rn` is a method `obj.rn(case)` on the `named` base class** (grife in stdru,
  not a Go built-in; the "rn" name is a shorthand for "rendered name"). It takes
  `words = arr(obj.name_format)` and for each word slot reads that word's
  **already-computed case form** — for the `rod` case, a declinable word's
  `name_rod`; a `fixed_case` word is rendered verbatim (its `.name`, the same in
  every case, e.g. the genitive "великана" in "ключ великана"). So "Здесь нет
  серебрянного ключа" renders as `silverKey.rn("rod")`. `rn` only *reads* ready
  `name_*` fields — it never declines words itself.
  A plain string can of course be assembled manually too, e.g.
  `"Здесь нет {.name_rod}"`.
- The **grife script chooses** which case form to render depending on the sentence.
- The **executor** looks up an object mentioned by the user not only via `name` but
  also via the `name_*` forms (`name_rod … name_pr`), so the user can address an
  object in any grammatical case — `взять шкатулку` resolves an object declared
  only as `name: шкатулка` through its accusative `name_vin`. This is implemented
  in `executor.objectNamed`.
- **The Russian letters `ё`/`е` are interchangeable when matching a word.** An
  author may spell a name with either letter (`ёлка` vs `елка`), and a player may
  address an object in either spelling; command parsing folds `ё` → `е` (and
  `Ё` → `Е`) before comparing. The fold is applied **only to the 
  yo/е pair** — the rest of the comparison is exact (case, other diacritics are
  preserved), and it is done by a single shared helper (`executor.wordSame`)
  used for `name`/`name_*` look-ups (`objectNamed`), `syn` synonyms and role
  markers alike, so every word the player types is matched case-insensitively
  with respect to yo.
- **Russian case generation is kept in the engine as a single Go built-in**:
  `decline_ru(word, case, gender)`. It stays in Go because full Russian
  morphology is far too complex to reimplement in the mini language, and a
  hand-behaved Go function is the only sane way to get it right. `rn` does **not**
  call `decline_ru`; instead `decline_ru` **fills the `name_*` fields** of each
  word at compile time (see next bullet), and both `rn` and any manual script just
  read those pre-computed fields. **Everything around it is implemented in stdlib
  grife** — including the rendering function `rn` — so that an author can override
  the scheme and, say, support another language on top of the same mechanism.
- **A post-parse hook fills in missing forms.** The `decline_ru` built-in is used
  by a **post-parse pass over the sources**: after all objects are parsed, grifec
  runs the `game.on_compile` grife hook, which walks every declinable word
  (items and `word` objects whose `fixed_case` is falsy) and populates the missing
  `name_rod…name_pr` case fields — only where the author did not define them
  explicitly — using `decline_ru(word, case, word.gender)`; `fixed_case: true`
  words are skipped. Hence the author may hand-write any single form to override
  `decline_ru` on exceptions. This keeps the authored file concise while still
  letting the author override any specific form.

### Plural forms and many objects (`name_pl`, take all)

- **Plural is a first-class morphological axis, not a separate mechanism.** Just
  as a declinable word has the singular case fields `name_rod…name_pr`, it may
  carry **plural** case fields with a `_pl` suffix: `name_pl` (nominative plural;
  `name` stays the nominative **singular**, so the plural is always explicit),
  `name_rod_pl, name_dat_pl, name_vin_pl, name_tv_pl, name_pr_pl`. An author may
  hand-write any of them; the `game.on_compile` pass fills the missing ones.
- **Plural forms are generated by code, exactly like `decline_ru`** — the same
  ending-driven inflector gains a plural mode, exposed as a built-in parallel to
  `decline_ru` (e.g. `decline_pl_ru(word, case, gender)`). Yes — plural can be
  produced by code in the same way; nothing about the mechanism forbids it. The
  inflection is **markedly more irregular than singular** (notably the genitive
  plural: `патрон → патроны / патронов`, `шкатулка → шкатулки / шкатулок`,
  `ключ → ключи / ключей`, `окно → окна / окон`), so the author overrides the
  generated forms by hand where it matters — exactly the singular scheme. The built-in
  accepts the author's `gender`; `on_compile` populates `name_*_pl` only where not
  already defined, and only for words whose `fixed_case` is falsy.
- **The executor resolves a subject by both singular and plural `name_*` forms**,
  via the same `objectNamed` lookup (the plural fields are another set of matching
  forms, not a different code path). A command that names an object in the **plural**
  is a request to act on **every** matching instance, not just the first
  (`взять патроны` collects all reachable copies of the nominal slot), whereas a
  **singular** subject addresses one instance (`взять патрон`).
- **grife resolves "all" explicitly too** — a `всё`/`all`/`everything` keyword
  (whose translation is supplied by the stdlib, not hard-coded) stands for "every
  taking-actable object in reach", mirroring TADS 3's "take all". The stdlib's
  handling verb (`take`) is the reference; the generic mechanism is that a role may
  resolve to a **collection** of objects (possibly zero), and the verb's `do` is then
  invoked once per object — exactly how TADS "take all" / plural subjects drive
  repeated single-object actions. This records the **semantics**; the executor
  plumbing (a role yielding a list, repeated `do` calls) is future work and is not
  yet implemented.

### Prototype vs. instances (clone groups) — the world, not the template

- **A prototype (the declared object, e.g. `ammo`) is a template, not a world
  object.** It is not a thing the player can address, hold, or see; it exists to be
  `clone()`d. Unless the author explicitly places it in the world, it is located
  `none` and simply is not in scope for player commands.
- **Only instances (the clones `ammo1`, `ammo2`, …) are real objects in the world.**
  The player, and command resolution, deal with instances. When code
  independently `clone()`s an object the player *already has on hand*, there is no
  meaningful distinction between the "original" and the "clone" — both are just
  instances sharing a prototype. So the prototype is **not** itself candidate material
  for command subjects; clones are.
- **Grouping for the plural / take-all path is by shared name (and prototype).**
  All instances whose `name_*` (inherited or own) matches the plural form belong to
  the same nominal slot and are collected together (`взять патроны` = take `ammo1`,
  `ammo2`, …). The prototype, not being a world object, contributes no instance and
  is excluded from the group automatically (it cannot be in the reach/visible
  computation because it exists in no container).
- This is recorded as **design intent**; the executor-side collection of clone groups
  and the reach/visibility integration for plural "/take all" are not yet implemented.

### Conventions between the executor and the grife script

- The script must define a `player` object (the eyes through which the world is
  seen and the actor of actions).
- The script must define a `verb` object (as a template/prototype for verb-objects).
- `room`, `item`, `container`, `verb`, etc. are **ordinary grife objects** that
  the author writes in grife and inherits as needed — nothing is predefined.
  `verb` is "magic" only in one narrow sense: the executor knows that name and
  scans the state to find **every object inheriting from `verb`**, building its
  command table from them. With many verbs, an index over those objects may be
  built as an optimization.
- Finding objects by ancestor is done by a **separate Go function exported to
  grife**: `find_by_ancestor(proto)` returns an array of **references** to the
  objects whose ancestor chain includes `proto`, considering all parents under
  multiple inheritance. References let the caller read fields on the results
  directly. Its per-object mirror is the reservation method `obj.inherits(proto)`
  (next bullet). When only the object's identifier (`@obj` → its `id` string) is
  needed — for output, messages, or indexing — use the builtin `id(obj)`. The
  executor uses an equivalent Go search (e.g. over `verb`) rather than the grife
  function. `find_by_ancestor` does **not** restrict results to visible/reachable
  objects; that filtering is applied separately against `visible` / `reachable`
  when needed.
- For a **per-object** check, grife has the reserved object method
  `obj.inherits(proto)`, returning `true`/`false` whether `obj`'s ancestor chain
  includes `proto` (the reverse direction of `find_by_ancestor`, on a pair of
  objects). Like array/string methods it is a built-in dispatch before field
  lookup, so a field named `inherits` cannot shadow it.

### Visibility, reachability, and turn hooks

- **The game root is the stdlib's `game` object, customised in place via
  `!game:`.** There are no `*` singleton bases anymore; `game` and `player` are
  ordinary base objects declared by the library and overridden by the author
  with `!game:` / `!player:`. Because `*` is not an identifier character, no
  object id may start with `*` (a `*`-id or `*`-parent is a parse error). The
  executor resolves the game root directly as the `game` object (`GameObject`)
  and the player as the `player` object (`Validate`).

- **Visibility and reachability are distinct concepts.** An object may be visible
  but unreachable (e.g. the sky) or reachable but invisible (e.g. inside an opaque
  container). They must be computed — typically after every user command — and
  stored in service arrays of the state, conventionally named `visible` and
  `reachable`.
- The executor does **not** hard-code what is visible/reachable. A grife
  function performs the computation: picking all things in the room, things inside
  transparent containers, the user's inventory, other characters' inventories,
  "omnipresent" things (the sky, etc.) — whatever the game's standard-library model
  dictates. *(The stdlib maintains the two service arrays `game.visibles` /
  `game.reachables` each turn — `build_visibles` / `build_reachables`, see
  architecture-stdlib.md §8.10 — and its handling verbs additionally probe
  per-action reachability via `find_holder(item, loc)` (see architecture-stdlib.md
  §8.9). The executor's subject resolution (`resolveObject`) deliberately does
  **not** filter by location — it finds an object by `name_*` anywhere, and grife
  decides whether it is in fact here to act on.)*
- **Lifecycle hooks live on the `game` object.** The engine recognizes
  three optional hooks, each evaluated like a verb's `do` (a `=>` function
  (or a plain string) rendered to text) by the executor:
  - `on_start` — runs once during startup, before the very first turn. It is the
    single point through which a game composes its startup output; the executor
    hard-codes no startup verbs (the author typically uses the `intro` field on
    the `game` object for the welcome and returns `look.do()` for the starting
    location);
  - `before_turn` — runs before each real (non-blank) turn, once the line's verb
    is known;
  - `after_turn` — runs after each real (non-blank) turn;
  - `unknown_verb` — called when a command's first word matches no `verb`;
  - `unknown_noun` — called when a command's subject names no object.
  The stdlib declares the hooks on the `game` base object with default bodies; a
  game **merges into `!game:`** and overrides the hooks, the metadata
  (`title`/`author`/`extra`) and `intro` as it likes. The executor resolves
  these against the `game` object (see §Game object), so overrides take effect
  and a relative field read such as `.title` inside a hook returns the
  overridden value. With no `game` object (a raw state), hooks are simply
  absent. `runHook`'s base object is thus the gameplay object, and a mutation
  like `.turn++` in `after_turn` is written to `game`, not lost.
  `before_turn` and `after_turn` receive a single `verb` argument: a reference to
  the resolved verb object for the current command (or `none` when the command
  has no matching verb). The executor resolves it with the same verb lookup as
  the command step, so a hook can inspect it — e.g. `verb.name`, or a `.fast`
  hint to skip the turn counter:
  ```grife
  .after_turn: verb => { if not verb.fast { .turn++ } }
  ```
  A missing `game` object or a missing hook is a silent no-op. A hook
  whose function returns `none` (e.g. one that only calls `debug(...)`) produces
  no output text. So the game's root object is ordinary state described in
  grife, and the executor merely invokes the hooks at the appropriate points of a
  turn.
  `unknown_verb` and `unknown_noun` each receive the unresolved word (`name`), bound
  to a single `name` parameter:
  ```grife
  .unknown_verb: name => { "Не понимаю глагол { name }, попробуйте переформулировать." }
  .unknown_noun: name => { "Не вижу здесь { name }." }
  ```
  They are the game's own phrasing of a command it cannot parse: the executor no
  longer hard-codes "unknown verb" / missing-subject messages. When a state has no
  `game` (or no hook / the hook yields no text), the executor falls back to a
  generic English error so a bad command is still reported rather than silently
  swallowed.

- To run the visibility/reachability computation at the right moments, a game may
  do so from its `before_turn`/`after_turn` hooks (or fold it into a verb), rather
  than any machinery built into the executor.

### Location and moving between rooms

- `location` is **not** a magic property that the executor knows about. It is just a
  link between the `player` object and a room (an ordinary field named
  `player.location`). The executor does not interpret it. Everything is done in
  grife: showing the new room's `name`/`desc` on entering it, and changing
  `player.location` to the destination.
- A room links to neighbouring rooms through its fields, conventionally named by a
  direction: `.n`, `.s`, `.e`, `.w` (or `.north`, etc.). Example:

  ```
  kitchen: room
  .n: @cellar
  .w: @parlor
  ```

- The script provides a **built-in list of the directions of the compass**
  (north/south/east/west, ...). When the executor sees a bare direction word
  (`n`, `north`, `с`, `север`) it maps it to the standard **`go` verb and invokes
  that verb's `action`. The author does write the `go` verb — it is an ordinary
  verb — and the executor just short-circuits direction words straight to it. This
  auto-substitution is a minor convenience on the executor's side and causes little
  confusion. Direction names and their aliases (`n`/`north`, `с`/`север`) live in
  the verb / dictionary data.

### Serializing the state

- grife knows nothing about saving. A save is a **serialization of the state to
  bytes**, best in the standard Go **GOB** format, which tolerates new fields
  added to Go structs. Publishing the game can also use GOB — the initial state
  is functionally no different from a saved mid-game state.
- Serialization is handled by the **serializer** component, which converts a
  `State` to/from GOB bytes in memory and does **no** file I/O. Deciding where the
  bytes go (a file, a database, over the network) is the player executable's job,
  not grife's.
- The **grife compiler (`grifec`, `cmd/grifec`)** is the release gate: it parses
  `.grife` sources, runs the game validation that the executor performs when a
  game starts, and writes the serialized GOB to a file. This keeps release-time
  and run-time contracts in lockstep — the same validation good for a shipped
  game is reused to reject a source set that would break the executor, without
  blurring the parser with game-specific conventions.

---

## 12. Summary of chosen decisions

| Topic | Decision |
|-------|----------|
| Types | static, inferred from value at declaration; `int` (`4`) and `float` (`4.0`) as separate Go-backed types; `bool` (`true`/`false`); `none` compatible with any type (type preserved); homogeneous arrays (rejected otherwise); string quotes optional in the declarative layer (YAML-like), mandatory in the code layer |
| Type tools | `type_of(x)` returns element type (for arrays too); `is_array(x)`; `is_function(x)`; `arr(x)` (array unchanged, single value -> one-element array, none -> none); conversions `int(x)`, `float(x)`, `str(x)`, `bool(x)`; `deep_equals(a,b)` for deep comparison; `find_by_ancestor(proto)` returns all objects inheriting from `proto`; `obj.inherits(proto)` (reserved object method) returns `true`/`false` whether `obj` inherits `proto` (Go fn exported to grife; no visibility filter) |
| Logic | uniform truthiness (only `none` and `false` are falsy; any other value — `0`, `""`, arrays, objects, ... — is truthy), used in `if`, ternary `cond ? a : b`, `for cond`, and `and`/`or`/`not` (word forms only — no `&&`/`||`); comparisons `== != < > <= >=` and membership `in`/`not in` (`x in arr`, `"key" in dict/obj`, `in none` is false; `not in` = `not (x in y)`, same precedence as `in`); `==`/`!=` by reference for arrays/dicts |
| Numeric ops | `int`/`float` distinct, no promotion (mixed arithmetic is an error); `int/int` integer division; `%` int only; mixed comparisons are errors (explicit conversion required) |
| Array ops | homogeneous element type (`[]` = `none`, remembered once typed); indexing, Go-style slicing, `len` (`len(none)==0`); `a.append(x)` mutates & returns array; `+` never mutates (array+array/array+value = new array); `remove` (returns bool), `removeAt`, `insertAt` |
| String ops | methods on strings (`s.startsWith`, `s.endsWith`, `s.contains`, `s.split`) and `arr.join(sep)`; concatenation via `+`; no character-level analysis; strings must be quoted in code; multi-line strings are raw by default, `m"..."` folds EOLs (single EOL→space, blank line→one EOL); escapes `\\` `\"` `\'` `\n` `\{` `\}`; unrecognized escape `\x` → `x`; interchangeable `"`/`'` delimiters; code-layer `{...}` interpolation splices evaluated expressions |
| Morphology | declinable words carry `_case` forms (`rod/dat/vin/tv/pr`); `name` is the nominative (no `name_im`); a full name is an ordered list of `word` objects in the item's `.name_format` (the item itself is the head noun; `.name` is a single token, never containing a space); a word declines by default, `.fixed_case: true` renders it verbatim (e.g. the genitive "великана" in "ключ великана"). Render the full name via the `rn` method `obj.rn(case)` (stdlib, on `named`), which walks `.name_format` and reads each slot's ready case form (`name_rod`, …), verbatim for fixed words. The executor resolves a mentioned object by `name` or any `name_*` case form, so the player can address it in any case. Russian generation stays in the engine as the Go built-in `decline_ru(word, case, gender)`, which fills each word's `name_*` fields at compile time (the author may hand-write exceptions); `rn` reads only ready fields. The surrounding scheme is stdlib grife, run by the `on_compile` hook over the sources. Authors can override any form or support another language by redefining `rn` |
| Inheritance | dot-objects, lists of parents (multiple inheritance); left-to-right resolution, leftmost field wins. Reference (not copy): non-overridden parent fields live. Diamond allowed (parents may share an ancestor; leftmost wins), only cycles rejected. `room:` = root (no parent); `object`/`clone(obj)` create new runtime instances (generated IDs, see §8.6); `deep_clone(obj)` breaks inheritance; `super()` in an overridden method re-dispatches it on the nearest ancestor |
| Snippets | lazy evaluation, multiline `{ ... }`, `;`/newline separate; nested string code supported recursively with a depth guard; strings must be quoted in code — a multi-line string is raw by default, `m"..."` folds single EOLs to spaces and blank lines to one EOL; `\{` escapes a literal brace |
| Object access | bare `.` = current object; dictionary paths; object references in the data layer written with a leading `@` (`obj.field: @other`); `@` accepted and ignored in parent lists (`a: @b` == `a: b`) |
| Scopes | `{ }` base, `if/else`, `for x in y { }` (single loop variable; y array → elements, dict → keys with values via `y[x]`, int → 0..y-1, none → empty loop; index via a manual counter, no two-var form) and `for cond { }` (condition-controlled loop; no separate `while`), scope-local variables. `=` declares-or-assigns in Python style (`total = v` creates a local if new, mutates if existing); a bare *global* name (declared object/function) cannot be reassigned a value — only its fields can be assigned; `.` discriminates object field vs local variable. `break`/`continue` in loops; no `switch` |
| Functions | `=>` is a separator; **no closures** (a function sees only its parameters + the global surface; out of scope); short or block body; `return` optional — result is the last evaluated expression, or the last assigned value if the trailing statement is an assignment (meaningful for object fields, pointless for locals) |
| Object dictionaries | one type (no separate map); reflection via `get`/`set`/`keys`/`contains` + index syntax `obj["k"]`; empty dictionary value via the `object` keyword |
| State mutation | lazy snippets are read-only; explicit `=>` functions (verbs) may mutate the state |
| Built-in namespace | shadowing + surgical escape via `builtin.*`; no `_`-prefix |
| Cross-layer visibility | built-ins callable only inside snippets; data layer holds only data; `clone`/`deep_clone`/`len`/`sum` available in the code layer |
| Parser/AST | hand-written recursive descent + Pratt; custom AST; parse errors printed Rust-style (offending source line + a `^^^^^^` caret run under the token, with `file:line:column` in the margin) |
| Snippet storage | snippet objects next to data (via `__code`), each with a source position; the snippet↔source mapping lives in the state's optional debug info |
| Errors | parse (static, `file:line:col + source line + cause`, Rust-style caret with `file:line:column` in the margin) and runtime (dynamic, with snippet path trace; optional source excerpt via the state's debug info) |
| State access | public `Lookup(path)`/`Describe(obj)` API, shared by debugging and the executor |
| Debugging | `debug()` built-in (abstract sink, default stdout); cross-cutting diagnostics and readable state dump; optional state debug info (source files + snippet positions) enabling caret-style runtime errors; removable for release builds |
| Command loop | the player (cmd/congrife) owns the loop: reads a line, hands it verbatim to the executor, routes its per-command result (text→stdout, debug→stdout with `-v`, error→stderr), stops when a verb calls the `exit` builtin; the executor is a stateless per-command step that returns `(text, debug, error)`; `action` (`do`) is the single point grife is reached; no `input()` built-in; verbs carry `do` + name fields; `room`/`item`/`verb` are ordinary grife objects (`verb` magic only for finding verbs); visibility vs reachability computed by a grife fn into `visible`/`reachable`; lifecycle hooks on `game.on_start/before_turn/after_turn` (plus `unknown_verb`/`unknown_noun` for unparseable commands), invoked by the executor/player around startup and each turn; `location` is a plain player↔room link (no magic); the `go` verb is written by the author, the executor maps a bare compass word to it; `game`/`player` are ordinary stdlib base objects customised in place via `!game:`/`!player:` overrides (no `*` singleton bases); morphology via `name_*` and `word` (`.name_format` list, `.fixed_case`) rendered by `rn` (reads ready forms; engine `decline_ru` fills them at compile time; scheme in stdlib); state serialized via the serializer (Go GOB ↔ `[]byte`); storage decided by the player |
| Output | `print()` built-in and unassigned-string sugar emit text into a printed-output `[]string`, collected separately from `debug()` and prepended to the command's result text by the executor; any non-final statement that evaluates to a string and does not assign it (literal, call result, `if`/block branch whose value is a bare string) is sugar for `print(...)`; a value produced by an assignment never prints, even surfaced through `if`/block |
| Build & release | `grifec` (cmd/grifec) parses the sources, runs the executor's game validation, and writes a release `.grifegm` game plus a `.json` manifest of the `game` metadata (`title`/`author`/`extra`) beside it; `congrife` (cmd/congrife) loads that `.grifegm`, validates it again at start, and plays it; `player.location` must name an existing room (release/start contract, checked in the executor, not the parser) |
| Structure | parser → state → interpreter → executor → player (`cmd/`); game mechanics written in grife on the interpreter; builtin package for built-ins; serializer for GOB↔state conversion; `cmd/grifec` for release builds, `cmd/congrife` for playing |