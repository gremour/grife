# Standard Library Index — Game Mechanics Reference

**Purpose**: Quick navigation through `architecture-stdlib.md` (standard library semantics).  
**Usage**: Prefer this index over loading the full file. Load sections only when implementing new game mechanics.

---

## Document: `architecture-stdlib.md`

### Main Sections

| Section | Topic | Key Topics Covered |
|---------|-------|-------------------|
| **1. Base Objects** | Core types | `game`, `verb`, `room` — foundational objects for game world |
| **2. Verb/Command Model** | Role-based verbs | Command parsing, role assignments, action routing |
| **3. Grammatical Morphology** | Russian language support | `name`/`name_*` forms, `.decline_ru`, case handling (NOM, GEN, DAT) |
| **4. Built-in Words** | Lexical elements | `word`, `rn` — word list and random noun generation |
| **5. Namespace Constants** | Global identifiers | `IM`, `ROD`, `DAT`, `VIN`, `TV`, `PR` — case markers and roles |
| **6. Object Overrides** | Runtime customization | Using `!field:` to override stdlib object properties in place |

---

## Quick Reference

- **Base Objects**: Start with `room:` (root) → `kitchen: room` (child rooms). Inheritance uses key/value dicts with `clone()` semantics.
- **Verb System**: Commands map to verb roles (`IM`, `ROD`, etc.). Each role has specific handler logic.
- **Declension**: Russian grammatical forms use `.decline_ru` method; `name_*` suffixes indicate case/number variants.
- **Words Library**: Use `.word` and `.rn` for lexical operations (look up words, random nouns).
- **Override Syntax**: Apply `!field:` to customize existing objects without copying — e.g., `kitchen!desc:` overrides description.

---

## When to load full sections

Load specific sections of `architecture-stdlib.md` only when:
- Implementing a new command/verb → check §2 (verb model)
- Adding Russian morphological rules → review §3 (declension)
- Extending built-in words → examine §4 (word, rn)
- Customizing stdlib objects → study §6 (override syntax)

Use `index/stdlib-index.md` for most navigation tasks.

---

**End of Standard Library Index**
