# Web Layer Index — Hosting Architecture

**Purpose**: Quick navigation through `architecture-web.md` (hosting layer structure).  
**Usage**: Prefer this index over loading the full file. Load sections only when implementing new features.

---

## Document: `architecture-web.md`

### Main Sections

| Section | Topic | Key Topics Covered |
|---------|-------|-------------------|
| **1. Overview** | Two front-ends over shared host | Web player (`cmd/server`) + native desktop client (`cmd/grife`) |
| **2. Shared Session Host** | Core hosting logic | `internal/web/session.go` — game session lifecycle, state management |
| **3. Library Index** | Manifest merging | `internal/web/library.go` — GOB file loading, manifest merge for asset discovery |
| **4. Assets** | Embedded front-end resources | `internal/web/assets.go` + `assets/` directory — UI themes, CSS, JS |
| **5. i18n Translation** | Multi-language support | `i18n/*.json` dictionaries (en.json baseline, ru.json, etc.) served by `i18n.go` |
| **6. Transport Adaptation** | How cmd/server and cmd/grife use internal/web | Server: HTTP server over session host; Client: Wails native app using same core |

---

## Quick Reference

- **Shared Layer**: Both web and client front-ends use `internal/web/` — session management + asset loading.
- **Web Player**: `cmd/server/main.go` spins up HTTP server, routes requests to `session.go` handlers.
- **Desktop Client**: `cmd/grife/main.go` uses Wails framework, embeds same `internal/web` as content provider.
- **Assets**: Front-end UI lives in `internal/web/assets/` — served from both transport layers.
- **Translations**: Add new languages by adding `.json` to `i18n/` — picked up automatically.

---

## When to load full sections

Load specific sections of `architecture-web.md` only when:
- Implementing a new front-end feature → check §2–3 (session + library)
- Adding translations → review §5 (i18n structure)
- Creating a new client/server adapter → examine §6 (transport details)

Use `index/web-index.md` for most navigation tasks.

---

**End of Web Layer Index**
