# Architecture Index — Navigation Guide

**Purpose**: Quick navigation through `architecture.md` (engine semantics).  
**Usage**: Prefer this index over loading the full 1500-line file. Load sections only when implementing new features.

---

## Document: `architecture.md` (1497 lines)

### Main Sections

| Section | Topic | Key Topics Covered |
|---------|-------|-------------------|
| **1. Scope and purpose** | Two-layer design | Declarative data layer + imperative code layer |
| **2. Data model** | Core types & inference | Numbers, strings, booleans, arrays, nested dicts, functions, lazy snippets, `none` |
| **3. Code layer (snippets/functions)** | Lazy evaluation rules | When `{...}` evaluates, snippet scope, field reads |
| **4. Type system** | Static typing | Type inference at declaration, homogeneous arrays, empty arrays, reference lists |
| **5. Identifiers & naming** | Conventions | `snake_case` for identifiers, `UPPER_CASE` for constants, no reserved singletons |
| **6. Inheritance** | Reference-based inheritance | Key/value dicts as base objects, the `clone()` method semantics |
| **7. Built-in namespace** | Function registry | Functions available from grife: math, string manipulation, array helpers |
| **8. Error model & debugging** | Error reporting | How errors are structured for user-facing messages |
| **9. Parser & AST** | Lexing/parsing approach | Tokenization strategy, AST representation, precedence rules |
| **10. Project structure** | Library packages | `model/`, `parser/`, `executor/`, `interpreter/`, `builtin/`, `serializer/` |
| **11. Cross-layer visibility** | Data↔Code interaction | How snippets see object state, mutation effects |

---

## Quick Reference

- **Data layer**: YAML-like shorthand (`desc: A room.`) vs code layer (quoted strings mandatory).
- **Inheritance**: `clone()` copies base dict; field reassignment is lazy and evaluated on read.
- **Built-in functions**: Accessible from snippets (`len()`, `upper()`, `find_by_ancestor()`, etc.).
- **Override operator**: `!field:` to customise stdlib objects in place (no copy needed).

---

## When to load full sections

Load specific sections of `architecture.md` only when:
- Implementing a new built-in function → check §7 (built-in namespace)
- Changing inheritance semantics → review §6 (clone + reference dicts)
- Modifying error handling → see §8 (error model)
- Parsing changes → examine §9 (parser/AST approach)

Use `index/architecture-index.md` for most navigation tasks.

---

**End of Architecture Index**
