# Implementation gaps vs `architecture.md`

Open gaps found by auditing the parser (data layer + code layer + static checks)
and the interpreter against `architecture.md`. Keep this file in sync with the
code: as a gap is closed, delete its bullet and note it.

All documentation in this repository is written in English (see `AGENTS.md`).

---

## Runtime error traces: snippet path + source excerpt — `<interpreter>`

**Status: partly closed.** The **single-owner path** (`kitchen.desc`) is now wired:
`model.Program.Path` is filled by the parser (`codePass`: `o.ID + "." + fieldName`
for template blocks and field-functions; the function name for top-level
functions), and `interpreter` `runtime.path` prefixes every runtime error with
it. Coverage for nested calls and the source excerpt remain open:

- **Not done (deferred): the full nested call-chain trace** (`kitchen.desc →
  myFn → myFn2`). `runtime.stack` is still appended with `v.Fn.Params` in
  `callValue` (`interpreter/call.go:116-117`) but **never read**, and
  `annotate` (`call.go:126-129`) is still a no-op. A called function body runs
  in its own `EvaluateArgs` with its own `Program.Path` (its declaration path),
  so a nested error shows the deepest body's declaration path rather than the
  whole chain. Writes back to this file as a standalone gap:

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

**Verdict: partial.** The `set` builtin writing to an object (and `obj["k"] = v`
on an object field) is caught at runtime via `writeField`/`indexSet` →
`guardWrite`. What is not done: a *statically-known* lazy rejection of
`set(obj, k, v)` when `obj` provably resolves to an object. Detecting this
requires knowing that arg0 names an object (vs a dict/array/local), which is not
inferred statically today, so the static pass leaves these to the runtime guard.

---

## `readBlock` ignores quotes and `\` escapes — `<parser>`

**Verdict: partial.** `parser/parser.go` `readBlock` tracks only `{`/`}` depth:

- A `}` inside a double-quoted string within a snippet (e.g.
  `{ a := "x}y" }`) is mis-parsed as the block closer.
- `\{` / `\}` are not honored inside an **unquoted** template, so a literal
  brace cannot be escaped there — it starts a block instead.
- No nesting-depth guard exists in `readBlock` or the code lexer
  (`architecture.md` §4 calls for one).

---

## Multiline EOL folding is not implemented — `<parser>`

**Verdict: partial.** `architecture.md` §4 requires "single EOL → space, blank
line → one EOL" for quoted (multiline) strings in both layers. The parser joins
continuation lines with a raw `\n` and `parseQuoted` / `scanString` preserve it
verbatim, so no folding to spaces / orphaned-blank-line handling is applied.

---

## Assignment to a non-lvalue target — `<parser>`

**Verdict: partial.** `a+b = 3` is not rejected with a pointed "cannot assign to
a non-lvalue" message; it falls out as an `ExprStmt` and errors only via a
follow-on "unexpected token". (`architecture.md` §11.)

---

## Snippet / function positions lack columns — `<parser>`

**Verdict: partial.** `model.Snippet` and `model.Function` store `File`+`Line`
but no `Col` (`model/value.go`), so caret-style diagnostics for code errors point
at the line start rather than the exact token column. Everything else
(`model/ast.go`) carries a full `Pos{File,Line,Col}`.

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

**Verdict: partial (edge case).** `resolveTemplate(v, nil)` is used for
`KindDict` reads (`interpreter/eval.go:320`, `ops.go:340`), and `cloneValue`
shallow-copies a `KindTemplate`, so a cloned/embedded template with `.field`
fragments fails with "no base object". A correctness gap for `clone`d objects
holding templates.