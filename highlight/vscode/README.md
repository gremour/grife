# Grife syntax highlighting for VSCode

Syntax highlighting for the **Grife** interactive-fiction language
(`.grife` files). Contributed as a local VSCode extension under
`highlight/vscode`.

## What is highlighted

- `#` line comments;
- object declarations (`room:`, `kitchen: room`) and object/field labels
  (`.name:`, `kitchen.count:`, `.desc:`);
- `!` overrides of already-declared objects and fields (`!room:` rewrites an
  object, `!take.do:` replaces a single field);
- literals: numbers (`3`, `3.14`), booleans and `none`, `@object` references;
- quoted strings (`"…"` and `'…'`) with escape sequences and `{ … }`
  interpolation;
- array literals `[ … ]` **and unbracketed comma-lists** in the declarative
  layer (`names: в, на` is highlighted as an array of elements);
- `{ … }` snippets and `=>` function definitions, where the embedded code layer
  gets its own scopes:
  - keywords (`if`, `else`, `for`, `in`, `break`, `continue`, `return`, `and`,
    `or`, `not`, `object`, `builtin`),
  - identifiers and `.field` member access,
  - function calls,
  - operators (`+ - * / % == != < > <= >= ? : = =>`),
  - numbers, strings, `true` / `false` / `none`.

Unquoted prose in field values is colored as an unquoted string.

## Scope map

| Scope | Rendered as |
|-------|-------------|
| `comment.line.number-sign.grife` | comment |
| `entity.name.type.grife` | object name |
| `entity.name.function.grife` | field / function / local label |
| `entity.name.class.grife` | `@object` reference |
| `constant.numeric.grife` | number |
| `constant.language.grife` | `true` / `false` / `none` |
| `string.quoted.*.grife`, `string.unquoted.grife` | string |
| `string.interpolated.grife` | `{ … }` inside a string |
| `keyword.control.grife` | control keywords |
| `keyword.operator.grife` | operators |
| `support.function.grife` | function calls |
| `variable.other.grife`, `variable.other.member.grife` | identifiers |

## How to install (local extension)

1. Open VSCode and run **Extensions → "…" → Install from VSIX**, or use a
   workspace folder:

   ```sh
   code --install-extension highlight/vscode/grife-0.1.0.vsix
   ```

   (There is no `.vsix` committed; build one with
   [`vsce`](https://code.visualstudio.com/api/working-with-extensions/publishing-extension)
   from the `highlight/vscode` folder, or just copy the folder into
   `~/.vscode/extensions/`.)

2. Open any `.grife` file — highlighting applies automatically.

## Notes

- The declarative and code layers are matched independently, so a `{ … }`
  snippet's body—even multi-line—is scoped as code regardless of which field it
  lives in.
- Brace balance in snippets/interpolation is handled recursively, so nested
  blocks (`if { … } else { … }`, strings containing `{ … }`) color correctly for
  well-formed files.