// Package parser reads one or more .grife files and produces a model.State.
//
// The parse happens in two phases:
//   - AddFile reads each file line by line and records, in an intermediate
//     working state, the declared objects, their parent IDs and their own fields.
//     Because objects may be referenced before they are declared (Go-style),
//     parents and @-references are kept by ID at this stage and not resolved yet.
//   - Finalize resolves references and inheritance once every file has been
//     added: it rejects duplicate object IDs is not done here (done in AddFile),
//     verifies parents exist, and detects inheritance cycles (diamonds are
//     allowed; left-to-right parent resolution decides field precedence).
//
// Code blocks `{ ... }` inside field values are not parsed or executed at this
// stage: each block is stored as a model.Snippet (raw text + file + line).
// Interpretation is a later step.
package parser

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/gremour/grife/model"
)

// selfRefMarker is the transient Ref id used for a lone `.` self-reference in a
// declarative field value (e.g. the head noun in `.name_format: @gray, .`).
// `stampBase` rewrites it to the owning object's id once the owner is known, so
// it never survives past the parser.
const selfRefMarker = "."

// Parser accumulates source files and, on Finalize, builds the game State.
type Parser struct {
	state   *model.State
	current *model.Object // object being filled by .field declarations.
	fns     map[string]*model.Value
	// mergeObj, when non-nil, is the object currently being *merged* by a
	// `!obj:` override block (the merge keeps its parents and unchanged fields).
	// mergeOrig holds the field names directly declared on the object before the
	// block, so a re-declared field can capture its previous value as a shadow;
	// mergeSeen tracks the fields already set within the block (a duplicate is
	// an error). Both become non-nil only while a merge block is open.
	mergeObj  *model.Object
	mergeOrig map[string]bool
	mergeSeen map[string]bool
	// pos maps an object ID to the source position where it was declared, and
	// doubling as the duplicate-declaration registry (a present key = declared).
	pos map[string]Pos
	// overrides maps an override target to the position where it was overridden
	// with `!`. The key is the object ID (`!obj:`) or the dotted object.field
	// path (`!obj.field:`). It doubles as the single-override registry: because
	// the order in which files are parsed is not otherwise declared, a target
	// may be overridden at most once, so a repeated `!` is an error.
	overrides map[string]Pos
	// consts maps a named constant to the position where it was declared; it
	// doubles as the duplicate-constant registry (a present key = declared).
	consts map[string]Pos
	// sources keeps the original lines of every added file (keyed by the file
	// name passed to AddFile), so diagnostics rendered after parsing — in
	// Finalize — can still show the offending source line.
	sources map[string][]string
}

// New returns an empty parser.
func New() *Parser {
	return &Parser{
		state:     model.NewState(),
		fns:       make(map[string]*model.Value),
		pos:       make(map[string]Pos),
		overrides: make(map[string]Pos),
		consts:    make(map[string]Pos),
		sources:   make(map[string][]string),
	}
}

// AddFile feeds one grife source file into the parser. name is used for
// diagnostics (file : line). Files may be added in any order; objects declared
// in different files share one flat namespace, so declaring the same object ID
// twice (even in different files) is an error.
func (p *Parser) AddFile(name string, data []byte) error {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	p.sources[name] = lines
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		ln := i + 1
		// A whole-line comment never starts a multi-line value: its quotes and
		// braces are comment text, not syntax. Parse it as an ordinary line (the
		// comment is stripped inside parseLine) and move on.
		if isCommentLine(line) {
			if err := p.parseLine(name, line, ln); err != nil {
				return p.render(err)
			}
			continue
		}
		// A value may span several physical lines: a multi-line quoted string,
		// or a multi-line `{ ... }` snippet block. Gather the continuation lines
		// into a single logical line before parsing.
		if needsContinuation(line) {
			var sb strings.Builder
			sb.WriteString(line)
			j := i
			for needsContinuation(sb.String()) {
				if j+1 >= len(lines) {
					// Reached end of file with the value still open.
					pos := openPos(sb.String(), ln)
					pos.File = name
					return p.render(parseErrorf(pos, "%s", unterminatedReason(sb.String())))
				}
				next := lines[j+1]
				// A comment line is not part of an unclosed STRING literal: if it
				// is reached while a quoted string is still open, the literal was
				// never terminated. Inside a `{ ... }` code block, however,
				// comment lines are valid and just continue the block.
				if isCommentLine(next) && quoteOpen(sb.String()) {
					pos := openPos(sb.String(), ln)
					pos.File = name
					return p.render(parseErrorf(pos, "unterminated string literal"))
				}
				j++
				sb.WriteString("\n")
				sb.WriteString(next)
			}
			if err := p.parseLine(name, sb.String(), ln); err != nil {
				return p.render(err)
			}
			i = j
			continue
		}
		if err := p.parseLine(name, line, ln); err != nil {
			return p.render(err)
		}
	}
	return nil
}

// isCommentLine reports whether line is a whole-line comment (ignoring leading
// whitespace). Braces and quotes in such a line are comment text.
func isCommentLine(line string) bool {
	return strings.HasPrefix(strings.TrimSpace(line), "#")
}

// needsContinuation reports whether line ends in the middle of a multi-line
// value: either inside an unclosed double-quoted string or inside an open
// `{ ... }` snippet block. Quotes and brace depth are tracked together, treating
// braces inside a string as literal text and respecting the `\"` escape.
func needsContinuation(line string) bool {
	depth := 0
	var q byte
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			// Skip the escaped byte so a `\"`/`\'` does not toggle the quote.
			if i+1 < len(line) {
				i++
			}
		case '"', '\'':
			q = toggleQuote(q, line[i])
		case '{':
			if q == 0 {
				depth++
			}
		case '}':
			if q == 0 {
				depth--
			}
		}
	}
	return q != 0 || depth > 0
}

// unterminatedReason returns the diagnostic message for a multi-line value that
// reaches the end of its file still open.
func unterminatedReason(line string) string {
	depth := 0
	var q byte
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			if i+1 < len(line) {
				i++
			}
		case '"', '\'':
			q = toggleQuote(q, line[i])
		case '{':
			if q == 0 {
				depth++
			}
		case '}':
			if q == 0 {
				depth--
			}
		}
	}
	if q != 0 {
		return "unterminated string literal"
	}
	if depth > 0 {
		return "unterminated { ... } block"
	}
	return "unterminated value"
}

// openPos returns the 1-based column of the first `"` or `{` that opens a
// multi-line value, on the logical line starting at line ln.
func openPos(line string, ln int) Pos {
	// The logical line always lives in the same file as the key of the error;
	// file name is filled in by the caller via addFile context. We only need the
	// line/column here.
	dqi := strings.IndexByte(line, '"')
	sqi := -1
	if dqi < 0 {
		sqi = strings.IndexByte(line, '\'')
	}
	bi := strings.IndexByte(line, '{')
	q := -1
	switch {
	case dqi >= 0 && sqi >= 0:
		if dqi < sqi {
			q = dqi
		} else {
			q = sqi
		}
	case dqi >= 0:
		q = dqi
	case sqi >= 0:
		q = sqi
	}
	col := 0
	switch {
	case q >= 0 && (bi < 0 || q < bi):
		col = q + 1
	case bi >= 0:
		col = bi + 1
	default:
		col = len(line) - len(strings.TrimLeft(line, " \t")) + 1
	}
	return Pos{Line: ln, Col: col}
}

// hasFunction reports whether raw contains a top-level `=>` function separator
// (not inside a quoted string or a `{ ... }` block).
func hasFunction(raw string) bool {
	_, _, ok := splitFunction(raw)
	return ok
}

// quoteOpen reports whether line ends inside an unclosed quoted string
// (double- or single-quoted), ignoring braces. It respects the `\` escape.
func quoteOpen(line string) bool {
	var q byte
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			if i+1 < len(line) {
				i++
			}
		case '"', '\'':
			q = toggleQuote(q, line[i])
		}
	}
	return q != 0
}

// toggleQuote tracks the currently-open string delimiter. q is the open quote
// (0 when none); c is the current byte. Inside a string only the matching
// delimiter closes it; outside, either `"` or `'` opens one. So `'` inside a
// `"`-delimited string (and vice versa) is literal content — the same
// interchangeable-quote rule the code-layer lexer applies (code.go §scanString).
func toggleQuote(q, c byte) byte {
	if q != 0 {
		if c == q {
			return 0
		}
		return q
	}
	if c == '"' || c == '\'' {
		return c
	}
	return 0
}

// splitFunction splits an explicit `=>` function value `params => body` at the
// first top-level separator (outside quotes and braces). It returns ok=false if
// there is no such separator.
func splitFunction(raw string) (params, body string, ok bool) {
	depth := 0
	var q byte
	for i := 0; i < len(raw)-1; i++ {
		switch raw[i] {
		case '\\':
			if i+1 < len(raw) {
				i++
			}
		case '"', '\'':
			q = toggleQuote(q, raw[i])
		case '{':
			if q == 0 {
				depth++
			}
		case '}':
			if q == 0 {
				depth--
			}
		case '=':
			if q == 0 && depth == 0 && raw[i+1] == '>' {
				return strings.TrimSpace(raw[:i]), strings.TrimSpace(raw[i+2:]), true
			}
		}
	}
	return "", "", false
}

// render turns a *ParseError into a Rust-style diagnostic (with the offending
// source line, looked up from the stored sources) and, for any other error,
// returns it as-is. It is the single place parse errors are formatted.
func (p *Parser) render(err error) error {
	var pe *ParseError
	if errors.As(err, &pe) {
		var line string
		if lines, ok := p.sources[pe.Pos.File]; ok && pe.Pos.Line-1 < len(lines) {
			line = lines[pe.Pos.Line-1]
		}
		return fmt.Errorf("%s", renderError(err, line))
	}
	return err
}

// parseLine handles one non-empty, non-comment line of a source file.
func (p *Parser) parseLine(file, line string, ln int) error {
	line = stripComment(line)
	col := len(line) - len(strings.TrimLeft(line, " \t")) + 1
	pos := Pos{File: file, Line: ln, Col: col}
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return nil
	}

	if strings.HasPrefix(trimmed, "!") {
		return p.parseOverride(pos, trimmed)
	}
	if strings.HasPrefix(trimmed, ".") {
		return p.parseField(pos, trimmed)
	}
	// A declaration whose leading id part contains a dot (`a.b.c: v`) is a
	// detached qualified field write. That form is forbidden in the declarative
	// data layer: a field is declared with a leading `.field:` beneath its
	// object's declaration, and an already-declared object/field is changed via
	// the `!` override operator.
	if left, _, found := cutOnColon(trimmed); found && strings.Contains(left, ".") {
		return parseErrorf(pos, "field %q must be declared with a leading dot beneath its object, or overridden with `!`", strings.TrimSpace(left))
	}
	// `NAME = value` is a named constant declaration (in the declarative data
	// layer); the left side must be a plain identifier.
	if name, _, isConst := splitConstant(trimmed); isConst {
		return p.parseConstant(pos, name, trimmed)
	}
	return p.parseObject(pos, trimmed)
}

// splitConstant splits a top-level constant declaration `NAME = value` at the
// first top-level `=` (outside quotes/braces) that is not part of `=>` or `==`,
// returning the trimmed constant name and the right-hand value text. It reports
// ok=false when the line is not a constant declaration: it has no plain equal
// sign, or its left side is not a bare identifier (so it is left to the object
// declaration parser).
func splitConstant(line string) (name, value string, ok bool) {
	// A constant's left side is a single identifier with no dot, '*' or ':'
	// prefix — anything else falls through to the object/de-qualified parsers.
	if line == "" {
		return "", "", false
	}
	end := 0
	for end < len(line) {
		c := line[end]
		if c == ' ' || c == '\t' {
			break
		}
		if c == ':' || c == '.' || c == '*' || c == '=' {
			return "", "", false
		}
		end++
	}
	lhs := strings.TrimSpace(line[:end])
	if !isIdentifier(lhs) {
		return "", "", false
	}

	depth := 0
	var q byte
	i := end
	for ; i < len(line)-1; i++ {
		switch line[i] {
		case '\\':
			if q != 0 && i+1 < len(line) {
				i++
			}
		case '"', '\'':
			q = toggleQuote(q, line[i])
		case '{':
			if q == 0 {
				depth++
			}
		case '}':
			if q == 0 {
				depth--
			}
		case '=':
			if q == 0 && depth == 0 && line[i+1] != '>' && line[i+1] != '=' {
				// Trim trailing spaces off the name.
				name := strings.TrimSpace(line[:i])
				if !isIdentifier(name) {
					return "", "", false
				}
				return name, line[i+1:], true
			}
		}
	}
	return "", "", false
}

// stripComment removes a trailing '#'-comment from line, leaving any '#'
// that appears inside a quoted string literal untouched. A '#' starts a
// comment and runs to the end of the PHYSICAL line (a multi-line value keeps its
// following lines). A '\\' inside a string does not close it, so it is not
// treated as a quote boundary.
func stripComment(line string) string {
	var q byte
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			// Skip the escaped character so a '\"' does not toggle the quote.
			if q != 0 && i+1 < len(line) {
				i++
			}
		case '"', '\'':
			q = toggleQuote(q, line[i])
		case '#':
			if q == 0 {
				// Comment runs to the end of this physical line; any further
				// lines (part of a multi-line value) are kept.
				if nl := strings.IndexByte(line[i:], '\n'); nl < 0 {
					return line[:i]
				} else {
					return line[:i] + line[i+nl:]
				}
			}
		}
	}
	return line
}

// parseObject handles a declaration `id:` or `id: parent1, parent2`.
func (p *Parser) parseObject(pos Pos, line string) error {
	idPart, parentPart, found := cutOnColon(line)
	if !found {
		return parseErrorf(pos, "expected object declaration `name:` or `name: parents`")
	}
	id := strings.TrimSpace(idPart)
	if id == "" {
		return parseErrorf(pos, "object name is empty")
	}
	if strings.HasPrefix(id, "*") {
		return parseErrorf(pos, "'*' singleton bases are no longer supported; declare a plain '%s' object and override it with '!%s:'", strings.TrimPrefix(id, "*"), strings.TrimPrefix(id, "*"))
	}
	if !isIdentifier(id) {
		return parseErrorf(pos, "invalid object name %q", id)
	}
	// A brand-new object declaration ends any open `!obj:` merge block: its
	// body no longer applies to the just-merged object.
	p.mergeObj, p.mergeOrig, p.mergeSeen = nil, nil, nil
	if _, exists := p.pos[id]; exists {
		return parseErrorf(pos, "duplicate object %q (already declared in %s)", id, p.pos[id].File)
	}

	parentPart = strings.TrimSpace(parentPart)
	parentPart = stripComment(parentPart)

	// `id: a, b => body` is an explicit `=>` function declaration (syntax
	// `name: arg1, arg2 => expression`), not an object inheritance list.
	if splitFn := hasFunction(parentPart); splitFn {
		if _, dup := p.fns[id]; dup {
			return parseErrorf(pos, "duplicate function %q", id)
		}
		valuePos := pos
		valuePos.Col = pos.Col + len(idPart) + 1 + (len(parentPart) - len(strings.TrimLeft(parentPart, " \t")))
		fn, err := parseValue(parentPart, valuePos)
		if err != nil {
			return err
		}
		p.fns[id] = fn
		return nil
	}

	parents, err := p.parseParentList(pos, id, parentPart)
	if err != nil {
		return err
	}

	p.current = model.NewObject(id, parents)
	p.state.Add(p.current)
	p.pos[id] = pos
	return nil
}

// parseConstant handles a top-level constant declaration `NAME = value`.
// Constants may hold any simple literal (none/int/float/bool/string) — a value
// that is not an object (ref/array/dict), a lazy template or a `=>` function is
// rejected. They live in their own namespace (`State.ConstantMap`) and are
// resolved by name in the code layer.
func (p *Parser) parseConstant(pos Pos, name, line string) error {
	if _, dup := p.consts[name]; dup {
		return parseErrorf(pos, "duplicate constant %q (already declared in %s)", name, p.consts[name].File)
	}
	// The value starts after `name`, the whitespace, the '=' and the following
	// whitespace; compute its column for nested diagnostics.
	eq := findEqual([]byte(line), len(name))
	if eq < 0 {
		return parseErrorf(pos, "malformed constant declaration %q", name)
	}
	valuePos := pos
	valuePos.Col += eq + 1
	v, err := parseValue(strings.TrimSpace(line[eq+1:]), valuePos)
	if err != nil {
		return err
	}
	switch v.Kind {
	case model.KindInt, model.KindFloat, model.KindBool, model.KindString, model.KindNone:
		// Simple literal: acceptable constant.
	default:
		return parseErrorf(pos, "constant %q must be a simple literal (number, string, bool or none), got %s", name, v.Kind)
	}
	p.consts[name] = pos
	p.state.AddConstant(name, v)
	return nil
}

// findEqual returns the index of the `=` in a constant declaration, scanning
// from start (one past the constant name). `=` is taken literally here because
// splitConstant already validated the line: there are no `=>`, `==`, quotes or
// braces to skip.
func findEqual(line []byte, start int) int {
	for i := start; i < len(line); i++ {
		if line[i] == '=' {
			return i
		}
	}
	return -1
}

// parseField handles a `.field: value` declaration on the current object.
// A field without a current object is an error.
func (p *Parser) parseField(pos Pos, line string) error {
	if p.current == nil {
		return parseErrorf(pos, "field declaration outside any object")
	}
	fieldPart, valuePart, found := cutOnColon(line)
	if !found {
		return parseErrorf(pos, "expected `.field: value`, got %q", line)
	}
	name := strings.TrimPrefix(strings.TrimSpace(fieldPart), ".")
	if name == "" {
		return parseErrorf(pos, "field name is empty")
	}
	if !isIdentifier(name) {
		return parseErrorf(pos, "invalid field name %q", name)
	}

	// The value starts after `.field:` and any leading whitespace; compute its
	// column for nested diagnostics.
	valuePos := pos
	lead := len(valuePart) - len(strings.TrimLeft(valuePart, " \t"))
	valuePos.Col = pos.Col + len(fieldPart) + 1 + lead

	val, err := parseValue(strings.TrimSpace(valuePart), valuePos)
	if err != nil {
		return err
	}

	// In a `!obj:` merge block an already-declared field is replaced (kept fields
	// stay put) and its previous directly-declared value is captured as a shadow
	// for super(); re-declaring the *same* field twice within one merge block is
	// still an error. Fields that were not on the object before are simply added.
	if p.current == p.mergeObj {
		if p.mergeSeen[name] {
			return parseErrorf(pos, "duplicate field .%s on object %q (in override)", name, p.current.ID)
		}
		p.mergeSeen[name] = true
		if p.mergeOrig[name] {
			if p.current.Shadow == nil {
				p.current.Shadow = make(map[string]*model.Value)
			}
			p.current.Shadow[name] = p.current.Fields[name]
		}
		stampBase(val, p.current)
		p.current.Fields[name] = val
		return nil
	}

	if _, exists := p.current.Fields[name]; exists {
		return parseErrorf(pos, "duplicate field .%s on object %q", name, p.current.ID)
	}
	stampBase(val, p.current)
	p.current.Fields[name] = val
	return nil
}

// parseParentList splits an object's parent list into parent object IDs.
// Parents are single identifiers, so the list may be separated by commas and/or
// whitespace: `a, b` and `a b` are equivalent (this lets an inheritance list be
// written without commas, as `thing: predescribed named`). A leading '@' in a
// parent is accepted and ignored.
func (p *Parser) parseParentList(pos Pos, id, parentPart string) ([]string, error) {
	var parents []string
	if parentPart == "" {
		return parents, nil
	}
	for _, raw := range strings.FieldsFunc(parentPart, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	}) {
		name := strings.TrimSpace(raw)
		// A leading '@' in a parent list is accepted and ignored.
		name = strings.TrimPrefix(name, "@")
		if name == "" {
			return nil, parseErrorf(pos, "empty parent name in object %q", id)
		}
		if strings.HasPrefix(name, "*") {
			return nil, parseErrorf(pos, "'*' singleton parents are no longer supported; override '%s' with '!%s:' instead", id, strings.TrimPrefix(name, "*"))
		}
		if !isIdentifier(name) {
			return nil, parseErrorf(pos, "invalid parent name %q in object %q", name, id)
		}
		parents = append(parents, name)
	}
	return parents, nil
}

// parseOverride handles an override declaration — a line beginning with `!`.
// There are three forms:
//
//	!obj:            block that *merges* into an existing object: its parents
//	                 and unchanged fields are kept, and the `.field:` lines that
//	                 follow replace the listed fields (capturing the previous
//	                 value as a shadow for super() when the field was already
//	                 directly declared on the object).
//	!!obj: [parents] block that *replaces* an existing object wholesale: its
//	                 parents and fields are reset (optionally to a new parent
//	                 list) and its body rebuilt, exactly as `!obj:` used to.
//	!obj.field: value
//	                 a single-field sugar (also `!obj.a.b: value` for a nested
//	                 dict path) that replaces one value and captures a shadow,
//	                 kept for convenience.
//
// Overriding an object or field that does not yet exist is an error, and a
// target may be overridden at most once (the order in which files are parsed is
// not otherwise declared — see the `overrides` registry).
func (p *Parser) parseOverride(pos Pos, line string) error {
	replace := strings.HasPrefix(line, "!!")
	body := strings.TrimSpace(strings.TrimPrefix(line, "!"))
	if replace {
		body = strings.TrimSpace(strings.TrimPrefix(body, "!"))
	}
	pathPart, valuePart, found := cutOnColon(body)
	if !found {
		return parseErrorf(pos, "expected `!object:`, `!!object:` or `!object.field: value`, got %q", line)
	}
	path := strings.TrimSpace(pathPart)
	if path == "" {
		return parseErrorf(pos, "override target is empty")
	}
	segs := strings.Split(path, ".")
	for _, s := range segs {
		if !isIdentifier(s) {
			return parseErrorf(pos, "invalid override target %q", path)
		}
	}
	if len(segs) == 1 {
		if replace {
			return p.parseOverrideReplace(pos, segs[0], valuePart)
		}
		return p.parseOverrideMerge(pos, segs[0], valuePart)
	}
	return p.parseOverrideField(pos, segs, valuePart)
}

// parseOverrideMerge handles `!obj:` — an in-place *merge* into an existing
// object. The object must already be declared; its parents and any fields not
// listed in the following `.field:` lines are kept, and the object becomes the
// current one so the block's body fills it in. A field that the block re-declares
// captures its previous directly-declared value as a shadow (see parseField), so
// a super() call in the new body re-dispatches to the original. Because the
// merge keeps parents, it takes no parent list — that belongs to `!!obj:`.
func (p *Parser) parseOverrideMerge(pos Pos, id, valuePart string) error {
	if _, dup := p.overrides[id]; dup {
		return parseErrorf(pos, "object %q already overridden (in %s)", id, p.overrides[id].File)
	}
	obj := p.state.Get(id)
	if obj == nil {
		return parseErrorf(pos, "cannot override undeclared object %q", id)
	}
	if parentPart := strings.TrimSpace(stripComment(valuePart)); parentPart != "" {
		return parseErrorf(pos, "'!%s:' keeps the object's parents; to replace the whole object (and set parents) use '!!%s:'", id, id)
	}
	p.mergeObj = obj
	p.mergeSeen = make(map[string]bool)
	p.mergeOrig = make(map[string]bool)
	for name := range obj.Fields {
		p.mergeOrig[name] = true
	}
	p.current = obj
	p.overrides[id] = pos
	return nil
}

// parseOverrideReplace handles `!!obj:` — a wholesale rewrite of an existing
// object (equivalent to the old `!obj:`). The object must already be declared;
// its parents and own fields (and any captured override shadows) are reset, and
// the object becomes the current one so the following `.field:` lines rebuild
// its body. A parent list after the colon (e.g. `!!obj: room`) supplies new
// parents; a bare `!!obj:` leaves the object parentless.
func (p *Parser) parseOverrideReplace(pos Pos, id, parentPart string) error {
	if _, dup := p.overrides[id]; dup {
		return parseErrorf(pos, "object %q already overridden (in %s)", id, p.overrides[id].File)
	}
	obj := p.state.Get(id)
	if obj == nil {
		return parseErrorf(pos, "cannot override undeclared object %q", id)
	}
	parentPart = strings.TrimSpace(parentPart)
	parentPart = stripComment(parentPart)
	parents, err := p.parseParentList(pos, id, parentPart)
	if err != nil {
		return err
	}
	// A wholesale replace ends any open merge block and rebuilds the object.
	p.mergeObj, p.mergeOrig, p.mergeSeen = nil, nil, nil
	obj.Parents = parents
	obj.Fields = make(map[string]*model.Value)
	obj.Shadow = make(map[string]*model.Value)
	p.current = obj
	p.overrides[id] = pos
	return nil
}

// parseOverrideField handles `!obj.field: value` (and nested dict paths such as
// `!obj.a.b: value`), replacing a single value on an existing object. The
// object must already be declared.
//
// A single-field override (`!obj.field:`) captures the object's previous
// directly-declared value for that field as a shadow, so a `super()` call in
// the new body re-dispatches to the original instead of recursing. When the
// field was not directly declared on the object (it was inherited, or is new)
// no shadow is captured, and `super()` in the new body falls through to the
// ancestor chain as usual. Nested dict-path overrides replace leaf values only
// and capture no shadow.
func (p *Parser) parseOverrideField(pos Pos, segs []string, valuePart string) error {
	objID := segs[0]
	key := strings.Join(segs, ".")
	fieldPath := strings.Join(segs[1:], ".")
	// The target must be addressable as `obj.field` (the dotted key), so an
	// object-level `!obj:` (keyed by the bare id) never collides with it.
	if _, dup := p.overrides[key]; dup {
		return parseErrorf(pos, "field %q on object %q already overridden (in %s)", fieldPath, objID, p.overrides[key].File)
	}
	obj := p.state.Get(objID)
	if obj == nil {
		return parseErrorf(pos, "cannot override field on undeclared object %q", objID)
	}

	valuePos := pos
	lead := len(valuePart) - len(strings.TrimLeft(valuePart, " \t"))
	valuePos.Col = pos.Col + len(strings.Join(segs, ".")) + 1 + lead

	val, err := parseValue(strings.TrimSpace(valuePart), valuePos)
	if err != nil {
		return err
	}

	// Single-field override: capture the previous directly-declared value as a
	// shadow for `super()`.
	if len(segs) == 2 {
		field := segs[1]
		if prev, ok := obj.Fields[field]; ok && obj.Shadow == nil {
			obj.Shadow = make(map[string]*model.Value)
			obj.Shadow[field] = prev
		}
		stampBase(val, obj)
		obj.Fields[field] = val
		p.overrides[key] = pos
		return nil
	}

	// Nested dict path: descend through existing dictionary fields and write
	// the last segment into the innermost map. The target field lives inside a
	// dict, never on the object itself, so no shadow is involved.
	dict := obj.Fields
	for _, seg := range segs[1 : len(segs)-1] {
		inner, exists := dict[seg]
		if !exists {
			return parseErrorf(pos, "field path segment %q on object %q does not exist", seg, objID)
		}
		if inner.Kind != model.KindDict {
			return parseErrorf(pos, "field path segment %q on object %q is not a dictionary", seg, objID)
		}
		dict = inner.Dict
	}
	last := segs[len(segs)-1]
	stampBase(val, obj)
	dict[last] = val
	p.overrides[key] = pos
	return nil
}

// Finalize resolves inheritance for the accumulated objects and returns the
// ready state. It checks that every parent exists, that inheritance has no
// cycles (diamonds are allowed: a shared ancestor is fine, and a field is
// resolved left-to-right across the parent list), and that every @-reference in
// a field value points at an existing object (no dangling references).
func (p *Parser) Finalize() (*model.State, error) {
	for _, o := range p.state.Objects() {
		for _, parentID := range o.Parents {
			if p.state.Get(parentID) == nil {
				return nil, p.render(parseErrorf(p.pos[o.ID], "object %q references unknown parent %q", o.ID, parentID))
			}
		}
	}
	// Dangling @-references in field values.
	for _, o := range p.state.Objects() {
		for name, v := range o.Fields {
			if err := p.checkRefs(o, name, v); err != nil {
				return nil, p.render(err)
			}
		}
	}
	// Cycle detection: walk each object's chain; keep a seen set per chain.
	for _, o := range p.state.Objects() {
		if err := p.checkCycles(o.ID); err != nil {
			return nil, p.render(err)
		}
	}
	for name, fn := range p.fns {
		p.state.AddFunction(name, fn)
	}
	if err := p.codePass(); err != nil {
		return nil, p.render(err)
	}
	// Carry the parsed files' source lines into the state as optional debug
	// info, so runtime errors rendered after deserialization (in the player) can
	// point into the source like parse errors do. Dropping it shrinks the binary.
	p.state.Sources = p.sources
	return p.state, nil
}

// codePass is the second (code-layer) parse run. Every `{ ... }` snippet and
// `=>` function body that was recorded as raw text by the data layer is turned
// into an AST (filling Snippet.Ast / Function.BodyAst) and statically checked.
// Lazy template snippets are read-only (mutation is an error there); explicit
// `=>` functions may mutate the state.
// objectNames returns the set of global names (object IDs and top-level function
// names), used by the static checker to reject lazy writes to provably-object
// targets (`set(obj,...)`) and to forbid assigning a value directly to a global
// name (`kitchen = 10`).
func (p *Parser) objectNames() map[string]bool {
	names := make(map[string]bool, len(p.state.Objects())+len(p.fns))
	for _, o := range p.state.Objects() {
		names[o.ID] = true
	}
	for name := range p.fns {
		names[name] = true
	}
	return names
}

func (p *Parser) codePass() error {
	seen := make(map[*model.Program]bool)
	objects := p.objectNames()
	do := func(ast *model.Program, lazy bool) error {
		if ast == nil || seen[ast] {
			return nil
		}
		seen[ast] = true
		return CheckProgramIn(ast, lazy, objects)
	}
	for _, o := range p.state.Objects() {
		// Process both the object's live fields and its captured override
		// shadows: a shadow holds the previously-declared value that a
		// `super()` re-dispatches to, and if it is a `=>` function its body must
		// be parsed and checked like any other.
		process := func(owner *model.Object, fieldName string, v *model.Value) error {
			switch v.Kind {
			case model.KindTemplate:
				for i := range v.Parts {
					b := v.Parts[i].Block
					if b == nil {
						continue
					}
					ast, err := ParseProgram(b.Text, p.snippetBasePos(b))
					if err != nil {
						return err
					}
					ast.Path = owner.ID + "." + fieldName
					b.Ast = ast
					if err := do(ast, true); err != nil {
						return err
					}
				}
			case model.KindFunction:
				_, err := p.parseAndCheckFn(&v.Fn, false, owner.ID+"."+fieldName)
				if err != nil {
					return err
				}
			}
			return nil
		}
		for fieldName, v := range o.Fields {
			if err := process(o, fieldName, v); err != nil {
				return err
			}
		}
		for fieldName, v := range o.Shadow {
			if err := process(o, fieldName, v); err != nil {
				return err
			}
		}
	}
	for name, fn := range p.fns {
		if _, err := p.parseAndCheckFn(&fn.Fn, false, name); err != nil {
			return err
		}
	}
	return nil
}

// parseAndCheckFn parses and statically checks one `=>` function body into its
// AST, filling Function.BodyAst. The raw body keeps its surrounding `{ }`;
// ParseProgram expects the interior, so those are stripped first. path is the
// owner path (object.fieldName, or the function name for a top-level function)
// used to label runtime errors from this body.
func (p *Parser) parseAndCheckFn(fn *model.Function, lazy bool, path string) (*model.Program, error) {
	body := trimOuterBraces(fn.Body)
	ast, err := ParseProgram(body, codeBasePos(fn.Body, fn.File, fn.Line))
	if err != nil {
		return nil, err
	}
	ast.Path = path
	fn.BodyAst = ast
	if err := CheckProgramIn(ast, lazy, p.objectNames()); err != nil {
		return nil, err
	}
	return ast, nil
}

// trimOuterBraces removes the surrounding whitespace and one outer pair of
// braces from b (the `{ ... }` wrapping a function body), mirroring how snippet
// text is stored without its braces.
func trimOuterBraces(b string) string {
	b = strings.TrimSpace(b)
	if len(b) >= 2 && b[0] == '{' && b[len(b)-1] == '}' {
		return strings.TrimSpace(b[1 : len(b)-1])
	}
	return b
}

// codeBasePos returns the absolute source position of a code body's first
// statement. `line` is the recorded position of the body's opening `{` (or, for
// a single-line `=>` value, its declaration line); `rawBody` is the body exactly
// as stored, which — for a `=>` function — still carries the newline(s) that
// separate the opening `{` from its first statement. When `{` ends its own line,
// adjusting for those newlines keeps every AST node (and so every runtime
// diagnostic and code-layer parse error) on its true source line; otherwise the
// naive base would point every line one low.
func codeBasePos(rawBody, file string, line int) model.Pos {
	base := model.Pos{File: file, Line: line}
	rest := rawBody
	if open := strings.IndexByte(rest, '{'); open >= 0 {
		rest = rest[open:] // start at the opening `{`
	}
	for i := 1; i < len(rest); i++ {
		c := rest[i]
		if c == '\n' {
			base.Line++
		} else if c != ' ' && c != '\t' && c != '\r' {
			break
		}
	}
	return base
}

// snippetBasePos returns the absolute source position of a lazy-snippet body's
// first statement. Unlike `=>` bodies, a snippet's stored text loses its leading
// whitespace (readBlock trims it), so the brace→statement newline gap is
// recovered from the retained source line instead: when everything after the `{`
// on its own line is whitespace, the body begins on the following line.
func (p *Parser) snippetBasePos(b *model.Snippet) model.Pos {
	base := model.Pos{File: b.File, Line: b.Line}
	if lines, ok := p.sources[b.File]; ok && b.Line >= 1 && b.Line <= len(lines) {
		rest := lines[b.Line-1]
		if b.Col > 0 && b.Col <= len(rest) {
			rest = rest[b.Col:] // the remainder of the brace line, after the `{`
		}
		if strings.TrimSpace(rest) == "" {
			base.Line++
		}
	}
	return base
}

// checkRefs recursively validates every KindRef in v, reporting any reference
// whose target object does not exist. It descends into arrays, dicts and
// templates (for nested values), labelling errors with the field path.
func (p *Parser) checkRefs(o *model.Object, field string, v *model.Value) error {
	switch v.Kind {
	case model.KindRef:
		if p.state.Get(v.Ref) == nil {
			return parseErrorf(p.pos[o.ID], "object %q field .%s has broken reference to unknown object %q",
				o.ID, field, v.Ref)
		}
	case model.KindArray:
		for i, e := range v.Array {
			if err := p.checkRefs(o, fmt.Sprintf("%s[%d]", field, i), e); err != nil {
				return err
			}
		}
	case model.KindDict:
		for k, e := range v.Dict {
			if err := p.checkRefs(o, field+"."+k, e); err != nil {
				return err
			}
		}
	case model.KindTemplate:
		// Blocks hold code, not @-references; nothing more to validate here.
	}
	return nil
}

// checkCycles reports an error if a cycle is reachable from start.
func (p *Parser) checkCycles(start string) error {
	visiting := make(map[string]bool)
	var visit func(id string) error
	visit = func(id string) error {
		if visiting[id] {
			return parseErrorf(p.pos[id], "inheritance cycle detected at object %q", id)
		}
		visiting[id] = true
		defer delete(visiting, id)
		for _, par := range p.state.Get(id).Parents {
			if err := visit(par); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(start)
}

// stampBase records the owning object on every KindTemplate reached through a
// field value, so a template's bare `.` resolves against its owner even after
// the value is copied (e.g. clone'd into a dict). Bases are set after the object
// is known; parseValue itself has no object context.
func stampBase(v *model.Value, owner *model.Object) {
	switch v.Kind {
	case model.KindTemplate:
		if v.Base == nil {
			v.Base = owner
		}
	case model.KindRef:
		if v.Ref == selfRefMarker {
			v.Ref = owner.ID
		}
	case model.KindArray:
		for _, e := range v.Array {
			stampBase(e, owner)
		}
	case model.KindDict:
		for _, e := range v.Dict {
			stampBase(e, owner)
		}
	}
}

// parseValue converts the textual value of a field into a model.Value. base is
// the position of the first byte of raw within the source line.
func parseValue(raw string, base Pos) (*model.Value, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return model.NewString(""), nil
	}

	// Explicit `=>` function value: `a, b => body`.
	if params, body, isFn := splitFunction(raw); isFn {
		return model.NewFunction(params, body, base.File, base.Line, base.Col), nil
	}

	// `object` is a fresh, empty dictionary value.
	if raw == "object" {
		return &model.Value{Kind: model.KindDict, Dict: make(map[string]*model.Value)}, nil
	}

	// `none` is the special empty value.
	if raw == "none" {
		return model.NewValueNone(), nil
	}

	// Unbracketed array: `a, b, c` (comma-separated). This is only attempted
	// when the value is unambiguously a list; otherwise it falls through to a
	// plain string below. Explicit strings with commas still work via quotes.
	if arr, err := parseBareArray(raw, base); arr != nil || err != nil {
		return arr, err
	}

	// Array literal: `[a, b, c]`. Elements are parsed and checked for a
	// homogeneous element type.
	if strings.HasPrefix(raw, "[") {
		return parseArray(raw, base)
	}

	// Reference to another object.
	if strings.HasPrefix(raw, "@") {
		target := strings.TrimSpace(raw[1:])
		if target == "" {
			return nil, parseErrorf(base, "empty object reference")
		}
		return model.NewRef(target), nil
	}

	// A lone `.` is a self-reference to the object in whose field the value is
	// declared (e.g. the head noun of a `.name_format`). It parses as a
	// reference to a transient marker that `stampBase` resolves to the owner.
	if raw == "." {
		return model.NewRef(selfRefMarker), nil
	}

	// Boolean literal.
	if raw == "true" {
		return model.NewBool(true), nil
	}
	if raw == "false" {
		return model.NewBool(false), nil
	}

	// Numeric literal.
	if isInt(raw) {
		n, _ := strconv.ParseInt(raw, 10, 64)
		return model.NewInt(n), nil
	}
	if isFloat(raw) {
		f, _ := strconv.ParseFloat(raw, 64)
		return model.NewFloat(f), nil
	}

	// Multistring literal: `m"..."` / `m'...'` folds physical EOLs (single EOL
	// -> space, blank line -> one EOL). A plain `"..."` / `'...'` keeps physical
	// line breaks verbatim (raw).
	if len(raw) >= 2 && raw[0] == 'm' && (raw[1] == '"' || raw[1] == '\'') {
		return parseQuoted(raw[1:], base, true, raw[1])
	}

	// Quoted string (`"` or `'`).
	if raw[0] == '"' || raw[0] == '\'' {
		return parseQuoted(raw, base, false, raw[0])
	}

	// Otherwise: unquoted string, possibly containing { ... } code blocks.
	return parseTemplate(raw, base)
}

// parseArray parses a `[ ... ]` array literal. Elements are separated by
// top-level commas, and each is parsed by parseValue. Arrays are homogeneous:
// the element type is inferred from the first non-none element and fixed; any
// later element whose (non-none) type differs is a parse error. base is the
// position of raw's first byte.
func parseArray(raw string, base Pos) (*model.Value, error) {
	closeIdx, err := matchingBracket(raw, 0, base)
	if err != nil {
		return nil, err
	}
	tail := strings.TrimSpace(raw[closeIdx+1:])
	if tail != "" {
		pos := base
		pos.Col += closeIdx + 1
		return nil, parseErrorf(pos, "unexpected characters after array literal")
	}

	inner := raw[1:closeIdx]
	var elems []*model.Value
	elemKind := model.KindNone
	// `[]` (or `[ ]`) is an empty array whose element type is still `none`, not
	// an array holding a single empty element.
	if strings.TrimSpace(inner) == "" {
		return model.NewArray(nil, model.KindNone), nil
	}
	spans := splitTopLevel(inner)
	// A bracketed reference list may also be written without commas: `[@gray .]`
	// is `[@gray, .]`. If the body holds a single whitespace-separated run of
	// reference tokens, split it into elements.
	if len(spans) < 2 {
		if ws, ok := expandRefWords(inner); ok {
			spans = ws
		}
	}
	for _, sp := range spans {
		if strings.TrimSpace(inner[sp.start:sp.end]) == "" {
			pos := base
			pos.Col += sp.start + 1
			return nil, parseErrorf(pos, "empty element in array literal")
		}
		el, err := parseValue(inner[sp.start:sp.end], base)
		if err != nil {
			return nil, err
		}
		if el.Kind != model.KindNone {
			switch {
			case elemKind == model.KindNone:
				elemKind = el.Kind
			case el.Kind != elemKind:
				pos := base
				pos.Col += sp.start + 1 // +1 skips the opening '['
				return nil, parseErrorf(pos, "array element type mismatch: expected %s, got %s", elemKind, el.Kind)
			}
		}
		elems = append(elems, el)
	}
	return model.NewArray(elems, elemKind), nil
}

// parseBareArray attempts to parse a comma-separated value `a, b, c` (without
// surrounding brackets) as an array. It returns nil (with nil error) when raw is
// *not* an unambiguous list, so the caller falls through to parseValue's normal
// single-value handling (typically a plain string). It is deliberately strict so
// `.title: Ready, steady, go` — a sentence with commas — stays a string:
//
//   - there must be a top-level comma (bracket/brace/quote depth zero);
//   - every element must be a single word: no spaces/tabs (a token, matching
//     identity/word rules), so multi-word strings are never collapsed;
//   - all elements must be of the same non-none type (homogeneous), or `none`.
//
// Quoted elements are allowed and compared by kind; if any check fails the
// whole value falls back to being a plain string.
func parseBareArray(raw string, base Pos) (*model.Value, error) {
	spans := splitTopLevel(raw)
	// A reference list may be written without commas at all, separated only by
	// whitespace (`@gray .` or `@gray @wolf`). Try that when there is no
	// top-level comma to split on.
	if len(spans) < 2 {
		if ws, ok := expandRefWords(raw); ok {
			spans = ws
		}
	}
	if len(spans) < 2 {
		return nil, nil // no top-level comma: a single value, not a list
	}
	var elems []*model.Value
	elemKind := model.KindNone
	for _, sp := range spans {
		part := strings.TrimSpace(raw[sp.start:sp.end])
		if part == "" {
			// An empty element (e.g. trailing comma) is not a clean list.
			return nil, nil
		}
		// Reject anything that is not a single token (no internal whitespace,
		// no parentheses), so a phrase or a parenthesised call like
		// `foo(a, b)` is never mistaken for an array.
		if strings.ContainsAny(part, " \t()") {
			return nil, nil
		}
		el, err := parseValue(part, base)
		if err != nil {
			// An element that does not parse as a clean value means the whole
			// string is not a list; fall back to a plain string.
			return nil, nil
		}
		if el.Kind != model.KindNone {
			switch {
			case elemKind == model.KindNone:
				elemKind = el.Kind
			case el.Kind != elemKind:
				return nil, nil // heterogeneous: not a clean list
			}
		}
		elems = append(elems, el)
	}
	return model.NewArray(elems, elemKind), nil
}

// matchingBracket returns the index of the bracket that closes raw[start]
// (which must be '['). Nested brackets and double-quoted strings are respected,
// so the closing of the outer '[' is not confused with a nested one. base is
// raw's position for diagnostics.
func matchingBracket(raw string, start int, base Pos) (int, error) {
	depth := 0
	var q byte
	for i := start; i < len(raw); i++ {
		switch raw[i] {
		case '\\':
			if q != 0 && i+1 < len(raw) {
				i++
			}
		case '"', '\'':
			q = toggleQuote(q, raw[i])
		case '[':
			if q == 0 {
				depth++
			}
		case ']':
			if q == 0 {
				depth--
				if depth == 0 {
					return i, nil
				}
			}
		}
	}
	pos := base
	pos.Col += start
	return 0, parseErrorf(pos, "unterminated array literal")
}

// elemSpan is a half-open [start,end) range into a string.
type elemSpan struct{ start, end int }

// splitTopLevel splits s on commas that sit at bracket/brace depth zero and
// outside double-quoted strings, returning each element's byte range. Nested
// arrays and `{ ... }` blocks are treated as single units, so a comma inside
// them does not split.
func splitTopLevel(s string) []elemSpan {
	var spans []elemSpan
	bracket, brace := 0, 0
	var q byte
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if q != 0 && i+1 < len(s) {
				i++
			}
		case '"', '\'':
			q = toggleQuote(q, s[i])
		case '[':
			if q == 0 {
				bracket++
			}
		case ']':
			if q == 0 {
				bracket--
			}
		case '{':
			if q == 0 {
				brace++
			}
		case '}':
			if q == 0 {
				brace--
			}
		case ',':
			if q == 0 && bracket == 0 && brace == 0 {
				spans = append(spans, elemSpan{start, i})
				start = i + 1
			}
		}
	}
	spans = append(spans, elemSpan{start, len(s)})
	return spans
}

// expandRefWords detects a reference list written without commas — a run of two
// or more whitespace-separated reference tokens (`@target` or a lone `.`, the
// self-reference), as in `.name_format: @gray .` or `.syn: @wild @wolf`. It
// returns the element spans for such a list, or ok=false if raw is not exactly
// that shape (a plain word, a single token, a quoted string, etc.). When it
// matches, every token necessarily contains no whitespace, so the spans are the
// words themselves.
//
// This lets an author omit the commas between references (a list is then
// unambiguously marked by the `@`/`.` of every token), the same convenience
// provided for inheritance lists. Comma-separated reference lists continue to
// work through splitTopLevel; this only kicks in when there is no top-level
// comma.
func expandRefWords(raw string) ([]elemSpan, bool) {
	var spans []elemSpan
	i, n := 0, len(raw)
	for i < n {
		for i < n && (raw[i] == ' ' || raw[i] == '\t' || raw[i] == '\r' || raw[i] == '\n') {
			i++
		}
		if i >= n {
			break
		}
		start := i
		for i < n && raw[i] != ' ' && raw[i] != '\t' && raw[i] != '\r' && raw[i] != '\n' {
			i++
		}
		word := raw[start:i]
		if !(word == "." || strings.HasPrefix(word, "@")) {
			return nil, false
		}
		spans = append(spans, elemSpan{start: start, end: i})
	}
	if len(spans) < 2 {
		return nil, false
	}
	return spans, true
}

// parseQuoted parses a quoted string delimited by q (`"` or `'`).
// Escapes follow the architecture: `\\` -> `\`, `\q` -> `q`, `\n` -> newline,
// `\{`/`\}` or any `\x` drop the slash and yield `x`. A `{` (not escaped) may
// open an embedded snippet; that is left for the interpreter stage, so for now
// a quoted string with an unescaped `{` is produced as a plain string.
// Physical EOLs (real line breaks in the source) are folded before unescaping
// when fold is true: a single EOL -> space, a blank line (two EOLs) -> one EOL;
// when fold is false the line breaks are preserved verbatim. base is the
// position of raw's first byte. The `m` prefix before the opening quote selects
// fold mode; a plain `"`/`'` string is raw.
//
// A quoted string that contains an unescaped `{ ... }` is an **interpolated
// template** (the same slice semantics as an unquoted template): each block is
// evaluated lazily by the interpreter and spliced into the literal text, while
// literal portions are unescaped as above. A `\{` is a literal brace and does not
// open a block. Thus `'От пальца остался {.n} обрубок.'` interpolates `.n`.
func parseQuoted(raw string, base Pos, fold bool, q byte) (*model.Value, error) {
	body := raw[1:]
	// Locate the closing quote — the first unescaped `q`. A `\q` inside the
	// string is a literal quote (content) and does not close it. This lets a
	// string contain quoted phrases and keeps the closing brace/quote detection
	// correct; without it an inner `q` would terminate the literal early.
	end := -1
	for i := 0; i < len(body); i++ {
		if body[i] == '\\' {
			i++ // skip the escaped byte, e.g. `\"`
			continue
		}
		if body[i] == q {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, parseErrorf(base, "unterminated string literal")
	}
	if strings.TrimSpace(body[end+1:]) != "" {
		pos := base
		pos.Col += end + 1 // just after the closing quote
		return nil, parseErrorf(pos, "unexpected characters after closing quote")
	}
	content := body[:end]
	if fold {
		content = foldEOLs(content)
	}

	// Interpolated template fallback: if the content holds an unescaped `{`,
	// splice `{ ... }` blocks into the literal text (evaluated lazily by the
	// interpreter), like an unquoted template. Literal portions are unescaped.
	if hasUnescapedBrace(content) {
		var parts []model.Part
		lit := strings.Builder{}
		i := 0
		for i < len(content) {
			c := content[i]
			if c == '\\' {
				if i+1 >= len(content) {
					break
				}
				next := content[i+1]
				if next == '{' || next == '}' {
					// `\{` / `\}`: a literal brace, not a block boundary.
					lit.WriteByte(next)
					i += 2
					continue
				}
				lit.WriteByte(unescapeByte(q, next))
				i += 2
				continue
			}
			if c == '{' {
				if lit.Len() > 0 {
					parts = append(parts, model.Part{Text: lit.String()})
					lit.Reset()
				}
				block, next, err := readBlock(content, i, base)
				if err != nil {
					return nil, err
				}
				parts = append(parts, model.Part{Block: block})
				i = next
				continue
			}
			lit.WriteByte(c)
			i++
		}
		if lit.Len() > 0 {
			parts = append(parts, model.Part{Text: lit.String()})
		}
		return &model.Value{Kind: model.KindTemplate, Parts: parts}, nil
	}

	var sb strings.Builder
	for i := 0; i < len(content); i++ {
		c := content[i]
		if c == '\\' {
			if i+1 >= len(content) {
				break
			}
			next := content[i+1]
			switch next {
			case '\\':
				sb.WriteByte('\\')
			case q:
				sb.WriteByte(q)
			case 'n':
				sb.WriteByte('\n')
			default:
				// Unknown or `{`/`}`: drop the backslash.
				sb.WriteByte(next)
			}
			i++
			continue
		}
		sb.WriteByte(c)
	}
	return model.NewString(sb.String()), nil
}

// unescapeByte maps a single escaped content byte to its unescape target,
// matching the plain-string switch in parseQuoted.
func unescapeByte(q, next byte) byte {
	switch next {
	case '\\':
		return '\\'
	case q:
		return q
	case 'n':
		return '\n'
	default:
		return next
	}
}

// hasUnescapedBrace reports whether s contains a `{` not preceded by a `\` (i.e.
// a snippet opener rather than an escaped literal brace).
func hasUnescapedBrace(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == '{' {
			return true
		}
	}
	return false
}

// parseTemplate parses an unquoted value that may contain `{ ... }` blocks. If
// there is no block the value is a plain string; otherwise it becomes a KindTemplate
// with interleaved literal parts and snippets. base is the position of raw's
// first byte.
func parseTemplate(raw string, base Pos) (*model.Value, error) {
	if !strings.ContainsRune(raw, '{') {
		return model.NewString(raw), nil
	}

	var parts []model.Part
	literal := strings.Builder{}
	i := 0
	for i < len(raw) {
		c := raw[i]
		if c == '\\' && i+1 < len(raw) && (raw[i+1] == '{' || raw[i+1] == '}') {
			// `\{` / `\}` a literal brace in an unquoted template: write the
			// brace unescaped and consume the backslash so it does not open a
			// snippet block.
			literal.WriteByte(raw[i+1])
			i += 2
			continue
		}
		if c == '{' {
			// Flush pending literal text.
			if literal.Len() > 0 {
				parts = append(parts, model.Part{Text: literal.String()})
				literal.Reset()
			}
			block, next, err := readBlock(raw, i, base)
			if err != nil {
				return nil, err
			}
			parts = append(parts, model.Part{Block: block})
			i = next
			continue
		}
		literal.WriteByte(c)
		i++
	}
	if literal.Len() > 0 {
		parts = append(parts, model.Part{Text: literal.String()})
	}
	return &model.Value{Kind: model.KindTemplate, Parts: parts}, nil
}

// foldEOLs applies the architecture's physical-EOL folding to a raw string body
// (before C-style unescaping, so escape sequences like `\n` are untouched): a
// single EOL is folded into a space, a blank line (two consecutive EOLs) into a
// single EOL. Runs of three or more EOLs collapse the same way after the first
// blank line is formed.
//
// Because continuation lines are indented in the source for readability, each
// physical line's leading/trailing whitespace is stripped so soft-wrapped prose
// reads as a flowing paragraph (a single EOL -> a single space), while explicit
// paragraph breaks survive.
func foldEOLs(s string) string {
	if !strings.Contains(s, "\n") {
		return s
	}
	lines := strings.Split(s, "\n")
	var sb strings.Builder
	blankRun := false
	for i, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if i == 0 {
			sb.WriteString(trimmed)
			continue
		}
		// A blank line (this line is empty) together with its EOL forms a
		// paragraph break: one EOL. Leading blanks are kept collapsed so two
		// blank lines still yield a single separator.
		if trimmed == "" {
			blankRun = true
			continue
		}
		if blankRun {
			sb.WriteByte('\n')
			blankRun = false
		} else {
			sb.WriteByte(' ')
		}
		sb.WriteString(trimmed)
	}
	return sb.String()
}

// maxBlockNesting is a safety ceiling on `{ ... }` nesting depth (architecture
// §4): practical need is one or two levels, so 64 is generous headroom against
// malformed files overflowing the stack.
const maxBlockNesting = 64

// readBlock reads a `{ ... }` block starting at raw[at] (the '{'), returning the
// snippet and the index just past the closing '}'. Nested `{`/`}` are tracked so
// a block containing another block stays intact. base is the position of raw's
// first byte; the snippet inherits its file and line.
//
// Syntax awareness beyond raw depth matching:
//   - a `}` inside a double-quoted string is literal and does not close the
//     block (and `\"` / `\\` escapes within that string are obeyed);
//   - `\{` / `\}` are literal braces outside strings and do not affect depth, so
//     an escaped brace in an unquoted template does not start/stop a snippet;
//   - nesting depth is guarded by maxBlockNesting.
func readBlock(raw string, at int, base Pos) (*model.Snippet, int, error) {
	depth := 0
	var stq byte // currently-open string delimiter (0 when none)
	for i := at; i < len(raw); i++ {
		c := raw[i]
		if stq != 0 {
			// Inside a string literal: braces are text. Honor the C-style
			// escape that makes the delimiter literal, and skip the char after
			// `\`.
			if c == '\\' && i+1 < len(raw) {
				i++
				continue
			}
			if c == stq {
				stq = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			stq = c
		case '\\':
			// `\{` / `\}` are literal braces: consume them without touching
			// depth. Any other `\x` is unchanged and does not affect depth.
			if i+1 < len(raw) && (raw[i+1] == '{' || raw[i+1] == '}') {
				i++
			}
		case '{':
			depth++
			if depth > maxBlockNesting {
				pos := base
				pos.Col += at
				return nil, 0, parseErrorf(pos, "block nesting too deep (limit %d)", maxBlockNesting)
			}
		case '}':
			depth--
			if depth == 0 {
				text := strings.TrimSpace(raw[at+1 : i])
				return &model.Snippet{Text: text, File: base.File, Line: base.Line, Col: base.Col + at}, i + 1, nil
			}
		}
	}
	pos := base
	pos.Col += at
	return nil, 0, parseErrorf(pos, "unterminated { ... } block")
}

// cutOnColon splits a line at the first ':', returning the two halves.
func cutOnColon(line string) (left, right string, found bool) {
	idx := strings.IndexByte(line, ':')
	if idx < 0 {
		return "", "", false
	}
	return line[:idx], line[idx+1:], true
}

// isIdentifier reports whether s is a valid grife identifier: letters, digits
// and underscores, not starting with a digit.
func isIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			continue
		}
		if i > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

// isInt reports whether s is a valid integer literal, optionally negative
// (unary minus is supported on the declarative data layer).
func isInt(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '-' {
		i = 1
		if len(s) == 1 {
			return false // a lone '-' is not a number
		}
	}
	for ; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// isFloat reports whether s is a valid float literal (digits with '.' /
// exponent), optionally negative via a leading unary minus.
func isFloat(s string) bool {
	if s == "" {
		return false
	}
	dot := false
	exp := false
	for i := 0; i < len(s); i++ {
		r := s[i]
		if r >= '0' && r <= '9' {
			continue
		}
		switch {
		case r == '.' && !dot && !exp:
			dot = true
		case (r == 'e' || r == 'E') && !exp && i > 0:
			exp = true
		case (r == '+' || r == '-') && (i == 0 || s[i-1] == 'e' || s[i-1] == 'E'):
			// leading sign of the mantissa (i == 0) or sign of the exponent
		default:
			return false
		}
	}
	return dot
}
