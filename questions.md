# Grife — open design questions

Open questions and gaps from reviewing `architecture.md` and `examples/features.grife`.
Each item is fixed by number. As a question is decided it is moved into
`architecture.md` and removed here.

---

## Excluded (per the minimal/Go philosophy — no action needed)

- Concurrency
- File / OS I/O and real network
- Exceptions (Go-like error propagation)
- Generics, interfaces
- Regular expressions (covered by string ops if added)
- A separate map type (dictionaries already serve this)
- Closures (already deferred)

---

_When a question is decided, move its content into `architecture.md` and remove it
from this list._