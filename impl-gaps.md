# Implementation gaps vs `architecture.md`

Open gaps found by auditing the parser (data layer + code layer + static checks)
and the interpreter against `architecture.md`. Keep this file in sync with the
code: as a gap is closed, delete its bullet and note it.

All documentation in this repository is written in English (see `AGENTS.md`).

---

## Runtime error traces: snippet path + source excerpt — `<interpreter>`

**Status: closed.** Runtime errors now carry the full **owner call chain plus
the source position** of the innermost failing expression:

- `model.Program.Path` is filled by the parser (`codePass`: `o.ID + "." + fieldName`
  for template blocks and field-functions; the function name for top-level
  functions).
- The interpreter prefixes every runtime error with its owner path and threads
  nested calls: as a runtime error bubbles up through each `callValue`
  (`interpreter/call.go`), `annotate` prepends the calling function's owner path,
  so the final message reads `kitchen.desc -> myFn -> myFn2: game.grife:1:0:
  undefined name "...".` The dead `runtime.stack` field was removed.
- Covered by `TestEvalNestedCallChainTrace`.

The optional source caret/excerpt (`^^^^^^` under the failing token) is not
implemented; it requires the state's optional debug info (source-file list +
snippet→source mapping), which the serializer does not carry yet. The path +
`file:line:col` position is always reported without it.

---

## `break` / `continue` outside a loop is not a parse-error — `<parser>`

**Status: closed.** `parser/check.go` now tracks loop nesting on
`codeChecker.loopDepth` (incremented around `ForIn`/`ForCond` bodies) and rejects
`break`/`continue` outside a loop with "break outside a loop" / "continue
outside a loop" (`checkStmt`). Covered by `TestStaticBreakContinueLoopContext`.

---

## Lazy-snippet mutation guard is not transitive — `<interpreter>`

**Status: closed.** The runtime backstop is now transitive: `callValue`
propagates the caller's `lazy` flag into the called function's evaluation
(`interpreter/call.go`, `EvaluateArgs(..., rt.lazy)`), so a lazy template snippet
cannot mutate the state through a mutating `=>` function. Direct `set(obj,k,v)`
was already guarded via `writeField`. Covered by
`TestEvalLazyCannotMutateThroughCalledFunction`.

## `set()` writing to an object not rejected *statically* in a lazy context — `<parser>`

**Status: closed.** The static pass now rejects `set(obj, k, v)` writing to a
*provable* global object inside a lazy template snippet:

- `CheckProgram` gained `CheckProgramIn(prog, lazy, objects)`; `codePass` feeds
  it the set of global object IDs (`p.objectNames()`), and `codeChecker.lookup`
  is paired with `isObjectName` (only a non-shadowed global object counts).
- In `checkCall`, a bare `set(...)` whose arg0 is an ident proven to name a
  global object is rejected in a lazy context with "cannot write to object ... in
  a lazy template".
- Targets that cannot be proven statically (unknown names, local dicts/arrays,
  string/computed keys) are still left to the runtime's transitive
  `guardWrite` backstop, exactly as documented. set() on an object remains legal
  inside explicit `=>` functions.
- Covered by `TestStaticLazySetOnObjectForbidden`.

---

## `readBlock` ignores quotes and `\` escapes — `<parser>`

**Status: closed.** `parser/parser.go` `readBlock` is now syntax-aware:

- A `}` inside a double-quoted string within a snippet no longer closes the block
  (`{ s: "x}y" }` parses correctly), honoring `\"`/`\\` inside the string.
- `\{` / `\}` in an **unquoted** template are literal braces: `readBlock` skips
  them without touching depth, and `parseTemplate` unescapes them (renders as
  `{`/`}`) instead of opening a snippet.
- A nesting-depth guard (`maxBlockNesting = 64`, architecture §4) rejects
  over-deep blocks with "block nesting too deep".

Covered by `TestReadBlockQuoteInsideSnippet`,
`TestReadBlockEscapedBraces`, `TestReadBlockTooDeepNesting`.

---

## Multiline EOL folding is not implemented — `<parser>`

**Status: closed.** `architecture.md` §4 requires "single EOL → space, blank
line → one EOL" for quoted (multiline) strings in both layers, and it is now
implemented:

- Data layer: `parser/parser.go` `foldEOLs` folds a raw string body's physical
  EOLs **before** C-style unescaping, so the explicit `\n` escape survives as a
  hard break. A single EOL → space, a blank line → one EOL; each line's leading
  and trailing whitespace is trimmed so indented continuation lines read as a
  flowing paragraph. Applied in `parseQuoted`.
- Code layer: `parser/code.go` `scanString` folds physical EOLs the same way,
  leaving the `\n` escape as an unfolded hard break.

Covered by `TestEOLFoldingDataLayer`, `TestEOLEscapingUnchanged`,
`TestParseStringEOLFolding`; the `features.grife` example's `.para` (and its
golden output) now render folded.

---

## Assignment to a non-lvalue target — `<parser>`

**Status: closed.** `parseStmt` now rejects a non-lvalue expression followed by
`=`/`:` (e.g. `a+b = 3`, `f() = 3`, `a+b : 3`) with "cannot assign to a
non-lvalue expression" instead of falling through to a misleading "unexpected
token". Covered by `TestParseNonLvalueAssignment`. (`architecture.md` §11.)

---

## Snippet / function positions lack columns — `<parser>`

**Status: closed.** `model.Snippet` and `model.Function` now store `Col`
(`model/value.go`), filled by the parser: templates set it via `readBlock`
(`base.Col + at` for the block's `{`), and `=>` functions inherit it from
`valuePos` (`NewFunction`). Covered by `TestTemplateField` (block line+col) and
`TestFunctionPositionColumns`. (`architecture.md` §11.)

---

## `object` keyword (fresh empty dict) is missing — `<parser>` / `<interpreter>`

**Status: closed.** `object` is now a code-layer keyword (`parser/code.go`
`tokObject`, lexed in `scanIdent`) parsed into a new AST node `model.ObjectLit`
(`model/ast.go`). At runtime it evaluates to a fresh empty `KindDict`
(`interpreter/expr.go`). The static checker treats it as an unknown-typed value
(`stUnknown`). Covered by `TestParseObjectKeyword` and
`TestEvalObjectKeyword` (which also exercises `d["a"] = 1` on the produced dict).

---

## `obj["k"] = v` index-write is not supported — `<parser>` / `<interpreter>`

**Status: closed.** `obj["k"] = v` / `arr[i] = v` are now parsed as mutation
lvalue targets (`parser/code.go` `parseStmt`: `*model.Index` target for `=`
only, never `:`-declaration) and evaluated by a new `indexSet`
(`interpreter/ops.go`), mirroring `indexGet` for arrays/dicts/objects. Array
element writes are a value-level change (allowed in lazy snippets, consistent
with `append`); dict/object writes are guarded from lazy contexts. Strings are
immutable (write → error). Covered by `TestParseIndexSetLvalue`,
`TestEvalIndexSet*`, `TestEvalIndexSetLazyForbidden`.

---

## Template inside a dict value resolves against `nil` base — `<interpreter>`

**Status: closed.** A `KindTemplate` now carries its **owner object** on
`model.Value.Base` (architecture §5: a template's `.` means the object in whose
field it is declared). The parser stamps it (`parser/parser.go` `stampBase`,
recursing into arrays/dicts) when a value is attached to an object field, and it
survives `clone` (shallow copy keeps the pointer). `renderTemplate` falls back
to `v.Base` when no owner is passed, so a template read out of a cloned dict
resolves `.x` correctly. Covered by `TestEvalCloneTemplateFromDict`.