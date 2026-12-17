// Code-layer parsing.
//
// The data-layer parser (see parser.go) gathers `.grife` files into a State,
// recording `{ ... }` snippets and `=>` functions as raw text. This file is the
// second pass that turns that raw code text into an AST suitable for the
// interpreter. It is deliberately separate: parsing data and parsing code are
// two distinct jobs, and the code layer owns the only real expression grammar
// in the language (precedence, calls, indexing, ...).
//
// The grammar follows architecture.md: hand-written recursive descent for
// statements and Pratt parsing for expression precedence. String literals are
// tokenised atomically (including their C-style escapes) so braces inside
// quoted strings never confuse the surrounding block or statement parsing.
package parser

import (
	"strconv"
	"strings"

	"github.com/gremour/grife/model"
)

// tokenKind enumerates lexical tokens produced by the code-layer lexer.
type tokenKind uint8

const (
	tokEOF tokenKind = iota
	tokNewline
	tokIdent
	tokNumber
	tokString
	tokField // `.name`
	tokDot   // `.`
	tokLBrace
	tokRBrace
	tokLParen
	tokRParen
	tokLBracket
	tokRBracket
	tokComma
	tokColon // `:` declaration
	tokSemi  // `;` statement separator (equivalent to a newline)
	tokAssign
	tokPlus
	tokMinus
	tokStar
	tokSlash
	tokPercent
	tokInc         // ++
	tokDec         // --
	tokPlusAssign  // +=
	tokMinusAssign // -=
	tokStarAssign  // *=
	tokSlashAssign // /=
	tokEq          // ==
	tokNeq         // !=
	tokLt          // <
	tokGt          // >
	tokLe          // <=
	tokGe          // >=
	tokQuestion    // ?
	tokAnd         // and (word)
	tokOr          // or (word)
	tokNot         // not (word)
	tokTrue        // true
	tokFalse       // false
	tokNone        // none
	tokIn          // in (used by `for x in seq`)
	tokIf
	tokElse
	tokFor
	tokBreak
	tokContinue
	tokReturn
	tokObject // object: a keyword producing a fresh empty dictionary
)

// token is one lexed element of a code fragment.
type token struct {
	kind tokenKind
	text string
	pos  model.Pos
	// parts carries the literal/expression parts of an interpolated string
	// (kind tokString with interpolation). It is nil for a plain literal.
	parts []model.StrPart
}

// codeLexer turns a code fragment's text into a slice of tokens, stopping at
// the first lexical error.
type codeLexer struct {
	src   string
	pos   model.Pos
	i     int
	toks  []token
	start model.Pos // position of the token currently being scanned
	depth int       // nesting depth of `{ ( [`; newlines on depth 0 separate statements
}

// ParseProgram parses a code fragment `text` into a Program. text is the block
// interior (the text between the outer `{` and `}` of a snippet or function
// body). pos is the position of text's first byte; each token's column is
// derived from it. On a syntactic problem it returns a *ParseError.
func ParseProgram(text string, pos model.Pos) (*model.Program, error) {
	var lx codeLexer
	lx.init(text, pos)
	if err := lx.scan(); err != nil {
		return nil, err
	}

	p := codeParser{toks: lx.toks}
	body, err := p.parseBlock(endTokNone, false)
	if err != nil {
		return nil, err
	}
	if p.cur().kind != tokEOF {
		return nil, parseTokErrorf(p.cur().pos, p.cur().text, "unexpected token %q", p.cur().text)
	}
	return &model.Program{Body: body}, nil
}

func (lx *codeLexer) init(src string, pos model.Pos) {
	lx.src = src
	lx.pos = pos
}

// peek returns the current char, or 0 at EOF.
func (lx *codeLexer) peek() byte {
	if lx.i >= len(lx.src) {
		return 0
	}
	return lx.src[lx.i]
}

// peekAt returns the char at offset n ahead, or 0.
func (lx *codeLexer) peekAt(n int) byte {
	j := lx.i + n
	if j >= len(lx.src) {
		return 0
	}
	return lx.src[j]
}

func (lx *codeLexer) emit(k tokenKind, text string) {
	lx.toks = append(lx.toks, token{kind: k, text: text, pos: lx.start})
}

// scan lexes the whole buffer into lx.toks, stopping early on error.
func (lx *codeLexer) scan() error {
	for {
		lx.skipSpace()
		c := lx.peek()
		if c == 0 {
			lx.toks = append(lx.toks, token{kind: tokEOF, pos: lx.pos})
			return nil
		}
		if c == '\n' && lx.depth == 0 {
			lx.start = lx.pos
			lx.advance()
			lx.toks = append(lx.toks, token{kind: tokNewline, text: "\n", pos: lx.start})
			continue
		}
		if c == '#' {
			// A `#` comment runs to the end of the line. The trailing newline is
			// left for the token loop to emit as a statement separator (or to be
			// skipped as whitespace inside brackets).
			for lx.peek() != 0 && lx.peek() != '\n' {
				lx.advance()
			}
			continue
		}
		lx.start = lx.pos
		if err := lx.scanOne(); err != nil {
			return err
		}
	}
}

func (lx *codeLexer) skipSpace() {
	for {
		c := lx.peek()
		if c == ' ' || c == '\t' || c == '\r' || (c == '\n' && lx.depth > 0) {
			lx.advance()
		} else {
			return
		}
	}
}

// advance consumes one byte, advancing the position bookkeeping.
func (lx *codeLexer) advance() {
	if lx.i >= len(lx.src) {
		return
	}
	if lx.src[lx.i] == '\n' {
		lx.pos.Line++
		lx.pos.Col = 1
	} else {
		lx.pos.Col++
	}
	lx.i++
}

func (lx *codeLexer) scanOne() error {
	c := lx.peek()
	switch c {
	case '{':
		lx.advance()
		lx.depth++
		lx.emit(tokLBrace, "{")
	case '}':
		lx.advance()
		if lx.depth > 0 {
			lx.depth--
		}
		lx.emit(tokRBrace, "}")
	case '(':
		lx.advance()
		lx.depth++
		lx.emit(tokLParen, "(")
	case ')':
		lx.advance()
		if lx.depth > 0 {
			lx.depth--
		}
		lx.emit(tokRParen, ")")
	case '[':
		lx.advance()
		lx.depth++
		lx.emit(tokLBracket, "[")
	case ']':
		lx.advance()
		if lx.depth > 0 {
			lx.depth--
		}
		lx.emit(tokRBracket, "]")
	case ',':
		lx.advance()
		lx.emit(tokComma, ",")
	case '.':
		return lx.scanDot()
	case '+':
		switch lx.peekAt(1) {
		case '+':
			lx.advance()
			lx.advance()
			lx.emit(tokInc, "++")
			return nil
		case '=':
			lx.advance()
			lx.advance()
			lx.emit(tokPlusAssign, "+=")
			return nil
		}
		lx.advance()
		lx.emit(tokPlus, "+")
	case '-':
		switch lx.peekAt(1) {
		case '-':
			lx.advance()
			lx.advance()
			lx.emit(tokDec, "--")
			return nil
		case '=':
			lx.advance()
			lx.advance()
			lx.emit(tokMinusAssign, "-=")
			return nil
		}
		lx.advance()
		lx.emit(tokMinus, "-")
	case '*':
		if lx.peekAt(1) == '=' {
			lx.advance()
			lx.advance()
			lx.emit(tokStarAssign, "*=")
			return nil
		}
		lx.advance()
		lx.emit(tokStar, "*")
	case '/':
		if lx.peekAt(1) == '=' {
			lx.advance()
			lx.advance()
			lx.emit(tokSlashAssign, "/=")
			return nil
		}
		lx.advance()
		lx.emit(tokSlash, "/")
	case '%':
		lx.advance()
		lx.emit(tokPercent, "%")
	case '=':
		return lx.scanEq()
	case '<':
		return lx.scanLt()
	case '>':
		return lx.scanGt()
	case '?':
		lx.advance()
		lx.emit(tokQuestion, "?")
	case '!':
		return lx.scanBang()
	case '"':
		return lx.scanString('"', false)
	case '\'':
		return lx.scanString('\'', false)
	case ':':
		lx.advance()
		lx.emit(tokColon, ":")
	case ';':
		lx.advance()
		lx.emit(tokSemi, ";")
	default:
		// A standalone `m` immediately before a quote (`m"..."`, `m'...'`) is the
		// multistring prefix: physical EOLs are folded into prose. Without the
		// prefix a string is raw and keeps physical line breaks verbatim.
		if c == 'm' && (lx.peekAt(1) == '"' || lx.peekAt(1) == '\'') {
			lx.advance() // consume 'm'; scanString advances the opening quote
			return lx.scanString(lx.peek(), true)
		}
		if isDigit(c) {
			return lx.scanNumber()
		}
		if isIdentStart(c) {
			return lx.scanIdent()
		}
		return parseTokErrorf(lx.pos, string(rune(c)), "unexpected character %q", string(rune(c)))
	}
	return nil
}

func (lx *codeLexer) scanDot() error {
	// A `.` followed by an identifier start is a field reference `.name`;
	// otherwise it is a lone dot (which is invalid here, reported by the parser).
	if isIdentStart(lx.peekAt(1)) {
		lx.advance() // consume '.'
		return lx.scanField()
	}
	lx.advance()
	lx.emit(tokDot, ".")
	return nil
}

func (lx *codeLexer) scanField() error {
	start := lx.i
	for isIdentPart(lx.peek()) {
		lx.advance()
	}
	lx.emit(tokField, lx.src[start:lx.i])
	return nil
}

func (lx *codeLexer) scanEq() error {
	if lx.peekAt(1) == '=' {
		lx.advance()
		lx.advance()
		lx.emit(tokEq, "==")
		return nil
	}
	lx.advance()
	lx.emit(tokAssign, "=")
	return nil
}

func (lx *codeLexer) scanBang() error {
	if lx.peekAt(1) == '=' {
		lx.advance()
		lx.advance()
		lx.emit(tokNeq, "!=")
		return nil
	}
	return parseTokErrorf(lx.pos, "!", "unexpected character %q", "!")
}

func (lx *codeLexer) scanLt() error {
	if lx.peekAt(1) == '=' {
		lx.advance()
		lx.advance()
		lx.emit(tokLe, "<=")
		return nil
	}
	lx.advance()
	lx.emit(tokLt, "<")
	return nil
}

func (lx *codeLexer) scanGt() error {
	if lx.peekAt(1) == '=' {
		lx.advance()
		lx.advance()
		lx.emit(tokGe, ">=")
		return nil
	}
	lx.advance()
	lx.emit(tokGt, ">")
	return nil
}

// scanNumber reads an int or float literal. A leading `-` is left to the parser
// (handled as unary minus); here we lex the unsigned digits with optional `.`
// and exponent.
func (lx *codeLexer) scanNumber() error {
	start := lx.i
	for isDigit(lx.peek()) {
		lx.advance()
	}
	// Fractional part.
	if lx.peek() == '.' && isDigit(lx.peekAt(1)) {
		lx.advance()
		for isDigit(lx.peek()) {
			lx.advance()
		}
	}
	// Exponent.
	if e := lx.peek(); e == 'e' || e == 'E' {
		if isDigit(lx.peekAt(1)) || ((lx.peekAt(1) == '+' || lx.peekAt(1) == '-') && isDigit(lx.peekAt(2))) {
			lx.advance() // e/E
			if p := lx.peek(); p == '+' || p == '-' {
				lx.advance()
			}
			for isDigit(lx.peek()) {
				lx.advance()
			}
		}
	}
	lx.emit(tokNumber, lx.src[start:lx.i])
	return nil
}

// scanIdent reads an identifier or a word keyword.
func (lx *codeLexer) scanIdent() error {
	start := lx.i
	for isIdentPart(lx.peek()) {
		lx.advance()
	}
	text := lx.src[start:lx.i]
	switch text {
	case "and":
		lx.emit(tokAnd, text)
	case "or":
		lx.emit(tokOr, text)
	case "not":
		lx.emit(tokNot, text)
	case "true":
		lx.emit(tokTrue, text)
	case "false":
		lx.emit(tokFalse, text)
	case "none":
		lx.emit(tokNone, text)
	case "in":
		lx.emit(tokIn, text)
	case "if":
		lx.emit(tokIf, text)
	case "else":
		lx.emit(tokElse, text)
	case "for":
		lx.emit(tokFor, text)
	case "break":
		lx.emit(tokBreak, text)
	case "continue":
		lx.emit(tokContinue, text)
	case "return":
		lx.emit(tokReturn, text)
	case "object":
		lx.emit(tokObject, text)
	default:
		lx.emit(tokIdent, text)
	}
	return nil
}

// scanString reads a quoted string literal, processing the C-style escapes the
// language recognises (`\\`, `\"`/`\'`, `\n`, `\{`, `\}`); any other escape drops
// the backslash. quote is the opening delimiter (`"` or `'`, interchangeable).
// fold selects the mode for physical EOLs inside a multi-line string: when true
// (the `m` multistring prefix) a single EOL folds into a space and a blank line
// into one EOL; when false (raw, the default) physical line breaks are preserved
// verbatim.
//
// An unescaped `{` opens an interpolation: an embedded code expression whose
// value is rendered and spliced into the string. The literal runs and each
// `{ ... }` expression become the parts of a tokString token (see StrPart), so
// the parser builds a StrInterp node. An escaped `\{` is a literal brace and is
// not interpolation. An unterminated string is an error.
func (lx *codeLexer) scanString(quote byte, fold bool) error {
	lx.advance() // opening quote
	var sb strings.Builder
	var parts []model.StrPart
	interp := false
	flush := func() {
		if sb.Len() > 0 {
			parts = append(parts, model.StrPart{Text: sb.String()})
			sb.Reset()
		}
	}
	for {
		c := lx.peek()
		if c == 0 {
			return parseErrorf(lx.pos, "unterminated string literal")
		}
		if c == quote {
			lx.advance()
			break
		}
		if c == '\\' {
			lx.advance()
			e := lx.peek()
			switch e {
			case '\\':
				sb.WriteByte('\\')
				lx.advance()
			case quote:
				sb.WriteByte(quote)
				lx.advance()
			case 'n':
				sb.WriteByte('\n') // explicit `\n` escape: a hard line break
				lx.advance()
			case '{':
				sb.WriteByte('{')
				lx.advance()
			case '}':
				sb.WriteByte('}')
				lx.advance()
			default:
				// Unrecognized escape: drop the backslash, keep the char.
				if e != 0 {
					sb.WriteByte(e)
					lx.advance()
				}
			}
			continue
		}
		if c == '{' {
			// Interpolation: an embedded code expression. Find its matching '}'
			// in the raw source (skipping nested strings and blocks), parse the
			// inner text as an expression, and record it as a part.
			interp = true
			open := lx.i
			openPos := lx.pos
			end, err := blockEnd(lx.src, open, openPos)
			if err != nil {
				return err
			}
			flush()
			innerPos := openPos
			innerPos.Col++ // the expression begins one column after '{'
			expr, err := parseInterpExpr(lx.src[open+1:end-1], innerPos)
			if err != nil {
				return err
			}
			parts = append(parts, model.StrPart{Expr: expr})
			// Advance past the whole `{ ... }` block, keeping lx.pos in sync.
			for lx.i < end {
				lx.advance()
			}
			continue
		}
		if c == '\n' {
			if !fold {
				// Raw mode: keep the physical line break and the following
				// line's indentation exactly as written. No folding.
				sb.WriteByte('\n')
				lx.advance()
				continue
			}
			// Multistring (fold) mode: fold prose the same way the data layer
			// does (foldEOLs) — trim trailing whitespace of the current line,
			// skip leading whitespace of the next, fold a single EOL to a space
			// and a blank line to one EOL. The explicit `\n` escape above is a
			// hard break and is never folded.
			trimTrailing(&sb)
			blank := false
			for {
				// Consume one newline, then any leading whitespace of the next
				// line. If the next visible byte is another newline, the line in
				// between is empty: a blank line.
				lx.advance()
				for lx.peek() == ' ' || lx.peek() == '\t' {
					lx.advance()
				}
				if lx.peek() == '\n' {
					blank = true
					continue
				}
				break
			}
			if blank {
				sb.WriteByte('\n') // blank line -> one EOL
			} else {
				sb.WriteByte(' ') // single EOL -> space
			}
			continue
		}
		sb.WriteByte(c)
		lx.advance()
	}
	plain := sb.String() // cache the literal for the non-interpolated emit
	flush()
	if interp {
		lx.toks = append(lx.toks, partsToken(parts, lx.start))
	} else {
		// Plain literal: single text part, reported as the bare string.
		lx.emit(tokString, plain)
	}
	return nil
}

// partsToken wraps interpolated string parts in a tokString token.
func partsToken(parts []model.StrPart, pos model.Pos) token {
	return token{kind: tokString, parts: parts, pos: pos}
}

// blockEnd returns the index just after the `}` that matches the `{` at index
// at. It skips quoted strings (both `"` and `'`, with backslash escapes) and
// nested `{ ... }` blocks, mirroring the way nested string code is read in the
// data layer (readBlock). base is the position of src[at] for diagnostics.
func blockEnd(src string, at int, base model.Pos) (int, error) {
	depth := 1
	i := at + 1
	for i < len(src) {
		c := src[i]
		switch c {
		case '{':
			depth++
			i++
		case '}':
			depth--
			if depth == 0 {
				return i + 1, nil
			}
			i++
		case '"', '\'':
			j, err := stringEnd(src, i, c, base)
			if err != nil {
				return 0, err
			}
			i = j
		default:
			i++
		}
	}
	return 0, parseErrorf(base, "unterminated interpolation block")
}

// stringEnd returns the index just past the closing quote of the string literal
// starting at src[at] (the opening quote, src[at] == quote). It handles
// backslash escapes and nested `{ ... }` interpolation blocks (so a `}` inside a
// nested string expression does not end the enclosing block).
func stringEnd(src string, at int, quote byte, base model.Pos) (int, error) {
	i := at + 1
	for i < len(src) {
		c := src[i]
		if c == '\\' {
			i += 2
			continue
		}
		if c == quote {
			return i + 1, nil
		}
		if c == '{' {
			j, err := blockEnd(src, i, base)
			if err != nil {
				return 0, err
			}
			i = j
			continue
		}
		i++
	}
	return 0, parseErrorf(base, "unterminated string literal")
}

// parseInterpExpr parses the raw text of a `{ ... }` interpolation into a single
// expression. It runs the same lexer+parser, so nested interpolations, method
// calls and quoted strings inside the block all work; the whole block text must
// be exactly one expression.
func parseInterpExpr(text string, pos model.Pos) (model.Expr, error) {
	var sub codeLexer
	sub.init(text, pos)
	if err := sub.scan(); err != nil {
		return nil, err
	}
	p := codeParser{toks: sub.toks}
	e, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if p.cur().kind != tokEOF {
		return nil, parseTokErrorf(p.cur().pos, p.cur().text, "unexpected token %q in interpolation", p.cur().text)
	}
	return e, nil
}

// trimTrailing removes trailing spaces and tabs from a string builder, so a
// line's trailing whitespace does not leak into a folded value.
func trimTrailing(sb *strings.Builder) {
	s := sb.String()
	trimmed := strings.TrimRight(s, " \t")
	sb.Reset()
	sb.WriteString(trimmed)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || isDigit(c)
}

// codeParser walks the token stream with recursive descent + Pratt.
type codeParser struct {
	toks []token
	i    int
}

// cur returns the current token.
func (p *codeParser) cur() token { return p.toks[p.i] }

// advance consumes and returns the current token.
func (p *codeParser) advance() token {
	t := p.toks[p.i]
	if t.kind != tokEOF {
		p.i++
	}
	return t
}

// peek returns the token `off` tokens ahead of the current one without
// consuming anything; at the end of input it repeatedly returns EOF.
func (p *codeParser) peek(off int) token {
	i := p.i + off
	if i >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[i]
}

// expect consumes the current token, demanding it be kind k, else errors.
func (p *codeParser) expect(k tokenKind, what string) (token, error) {
	if p.cur().kind != k {
		return token{}, parseTokErrorf(p.cur().pos, p.cur().text, "expected %s, found %q", what, p.cur().text)
	}
	return p.advance(), nil
}

// isStmtBoundary reports whether the current token ends a statement. Both a
// newline and a semicolon separate commands in the code layer.
func (p *codeParser) isStmtBoundary() bool {
	k := p.cur().kind
	return k == tokNewline || k == tokSemi
}

// skipBoundaries consumes any run of statement separators (newlines and
// semicolons) so the next token is the start of (or end of) a statement.
func (p *codeParser) skipBoundaries() {
	for p.isStmtBoundary() {
		p.advance()
	}
}

// skipNewlines consumes leading blank lines; used where only line breaks
// matter (never a semicolon, e.g. inside block bodies already handled).
func (p *codeParser) skipNewlines() {
	for p.cur().kind == tokNewline {
		p.advance()
	}
}

// sentinel for parseBlock "run to end" when there is no closing token.
const endTokNone tokenKind = 255

// parseBlock parses statements until the closing token kind close (or EOF when
// close == endTokNone). The closing token, if matched, is consumed.
func (p *codeParser) parseBlock(close tokenKind, _ bool) ([]model.Stmt, error) {
	var stmts []model.Stmt
	for {
		// Skip statement separators (blank lines and semicolons).
		p.skipBoundaries()
		k := p.cur().kind
		if k == tokEOF {
			break
		}
		if k == close {
			p.advance()
			return stmts, nil
		}
		st, err := p.parseStmt()
		if err != nil {
			return nil, err
		}
		stmts = append(stmts, st)
	}
	return stmts, nil
}

// assignOpText maps an assignment operator token to the Op string carried by an
// Assign node. Plain `=` carries ""; compound and update tokens keep their own
// text.
func assignOpText(k tokenKind) string {
	switch k {
	case tokAssign:
		return ""
	case tokPlusAssign:
		return "+="
	case tokMinusAssign:
		return "-="
	case tokStarAssign:
		return "*="
	case tokSlashAssign:
		return "/="
	default:
		return ""
	}
}

// parseStmt parses a single statement.
func (p *codeParser) parseStmt() (model.Stmt, error) {
	switch p.cur().kind {
	case tokIf:
		return p.parseIf()
	case tokFor:
		return p.parseFor()
	case tokBreak:
		t := p.advance()
		return &model.Break{Pos: t.pos}, nil
	case tokContinue:
		t := p.advance()
		return &model.Continue{Pos: t.pos}, nil
	case tokReturn:
		return p.parseReturn()
	case tokLBrace:
		// A `{ ... }` group is a block statement (delineated scope).
		pos := p.cur().pos
		p.advance()
		body, err := p.parseBlock(tokRBrace, false)
		if err != nil {
			return nil, err
		}
		return &model.BlockStmt{Pos: pos, Body: body}, nil
	}

	pos := p.cur().pos
	x, err := p.parseExpr()
	if err != nil {
		return nil, err
	}

	// An assignment / update: the parsed expression must be a valid lvalue and
	// be followed by `=` (declare-or-assign), a compound operator (`+=`, `-=`,
	// `*=`, `/=`) or `++`/`--` (which carry no RHS). Anything else is a plain
	// expression statement.
	switch x.(type) {
	case *model.Ident, *model.FieldRef, *model.Select:
		switch p.cur().kind {
		case tokAssign, tokPlusAssign, tokMinusAssign, tokStarAssign, tokSlashAssign:
			op := p.advance()
			value, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			return &model.Assign{
				Pos:    pos,
				Target: x,
				Op:     assignOpText(op.kind),
				Value:  value,
			}, nil
		case tokInc, tokDec:
			op := p.advance()
			return &model.Assign{Pos: pos, Target: x, Op: op.text}, nil
		}
	case *model.Index:
		switch p.cur().kind {
		case tokAssign, tokPlusAssign, tokMinusAssign, tokStarAssign, tokSlashAssign:
			op := p.advance()
			value, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			return &model.Assign{Pos: pos, Target: x, Op: assignOpText(op.kind), Value: value}, nil
		case tokInc, tokDec:
			op := p.advance()
			return &model.Assign{Pos: pos, Target: x, Op: op.text}, nil
		}
	}

	// A non-lvalue expression followed by `=` is a pointed assignment error
	// (e.g. `a+b = 3`), not a confusing "unexpected token" down the line.
	if p.cur().kind == tokAssign {
		return nil, parseErrorf(pos, "cannot assign to a non-lvalue expression")
	}
	return &model.ExprStmt{Pos: pos, X: x}, nil
}

// parseExprStmt parses an expression used as a statement.
func (p *codeParser) parseExprStmt() (model.Stmt, error) {
	pos := p.cur().pos
	x, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	return &model.ExprStmt{Pos: pos, X: x}, nil
}

// parseIf parses `if (cond) { ... } [else { ... }]`. The `if` token was already
// consumed. `else` is optional; a following `else if` is folded into a nested If
// in the else branch.
func (p *codeParser) parseIf() (model.Stmt, error) {
	pos := p.advance().pos // consume 'if'
	cond, err := p.parseCondOrExpr()
	if err != nil {
		return nil, err
	}
	body, err := p.parseBracedBlock("if body")
	if err != nil {
		return nil, err
	}
	node := &model.If{Pos: pos, Cond: cond, Body: body}
	// Optional else clause.
	p.skipNewlinesBeforeToken()
	if p.cur().kind == tokElse {
		p.advance()
		// `else if` chains: build a nested If as the else body.
		if p.cur().kind == tokIf {
			els, err := p.parseIf()
			if err != nil {
				return nil, err
			}
			node.Else = []model.Stmt{els}
		} else {
			elseBody, err := p.parseBracedBlock("else body")
			if err != nil {
				return nil, err
			}
			node.Else = elseBody
		}
	}
	return node, nil
}

// parseFor parses `for x in seq { ... }` or `for cond { ... }`, based on
// whether the token after `for` is an identifier followed by `in`, or an
// expression / `(`. The `for` token was already consumed.
func (p *codeParser) parseFor() (model.Stmt, error) {
	pos := p.advance().pos // consume 'for'
	p.skipNewlinesBeforeToken()

	// Header must be `in` or `(`/expression — a `{` here would be malformed.
	if p.cur().kind == tokLBrace {
		return nil, parseTokErrorf(p.cur().pos, p.cur().text, "expected a loop header before '{'")
	}

	// Try the `for x in seq` form: an identifier directly followed by `in`.
	if p.cur().kind == tokIdent {
		save := p.i
		varName := p.advance()
		if p.cur().kind == tokIn {
			p.advance()
			seq, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			body, err := p.parseBracedBlock("for body")
			if err != nil {
				return nil, err
			}
			return &model.ForIn{Pos: pos, Var: varName.text, Seq: seq, Body: body}, nil
		}
		p.i = save // not `x in`; rewind and parse as an expression / cond-loop
	}

	// `for cond { ... }` — the loop condition is a parenthesised or bare
	// expression.
	cond, err := p.parseCondOrExpr()
	if err != nil {
		return nil, err
	}
	body, err := p.parseBracedBlock("for body")
	if err != nil {
		return nil, err
	}
	return &model.ForCond{Pos: pos, Cond: cond, Body: body}, nil
}

// parseReturn parses `return [expr]`. The `return` token was already consumed.
func (p *codeParser) parseReturn() (model.Stmt, error) {
	pos := p.advance().pos // consume 'return'
	// A bare `return` (next token is a block closer, newline or EOF).
	switch p.cur().kind {
	case tokRBrace, tokNewline, tokSemi, tokEOF:
		return &model.Return{Pos: pos}, nil
	}
	val, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	return &model.Return{Pos: pos, Value: val}, nil
}

// parseCondParen parses `(expr)` after `if`/`for`, mandating the parentheses.
func (p *codeParser) parseCondParen() (model.Expr, error) {
	open, err := p.expect(tokLParen, "'('")
	if err != nil {
		return nil, err
	}
	_ = open
	cond, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokRParen, "')'"); err != nil {
		return nil, err
	}
	return cond, nil
}

// parseCondOrExpr parses the header of a `for` loop which is not of the
// `x in seq` form: either a parenthesised condition `(cond)` or a bare
// expression used as the loop condition.
func (p *codeParser) parseCondOrExpr() (model.Expr, error) {
	if p.cur().kind == tokLParen {
		return p.parseCondParen()
	}
	return p.parseExpr()
}

// parseBracedBlock parses a mandatory `{ ... }` block, consuming the braces,
// used as an if/for body (with a few statements). what labels the block in
// diagnostics (e.g. "if body").
func (p *codeParser) parseBracedBlock(what string) ([]model.Stmt, error) {
	if _, err := p.expect(tokLBrace, "'{' to open the "+what); err != nil {
		return nil, err
	}
	return p.parseBlock(tokRBrace, false)
}

// skipNewlinesBeforeToken consumes any newlines preceding the next token, used
// between a statement and a following `else` on its own line.
func (p *codeParser) skipNewlinesBeforeToken() {
	for p.cur().kind == tokNewline {
		p.advance()
	}
}

// parseExpr parses a full expression (ternary being the loosest binding).
func (p *codeParser) parseExpr() (model.Expr, error) {
	cond, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	return p.ternaryTail(cond)
}

func (p *codeParser) parseOr() (model.Expr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.cur().kind == tokOr {
		pos := p.advance().pos
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = &model.Binary{Pos: pos, Op: "or", L: left, R: right}
	}
	return left, nil
}

func (p *codeParser) parseAnd() (model.Expr, error) {
	left, err := p.parseNot()
	if err != nil {
		return nil, err
	}
	for p.cur().kind == tokAnd {
		pos := p.advance().pos
		right, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		left = &model.Binary{Pos: pos, Op: "and", L: left, R: right}
	}
	return left, nil
}

func (p *codeParser) parseNot() (model.Expr, error) {
	if p.cur().kind == tokNot {
		pos := p.advance().pos
		x, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		return &model.Unary{Pos: pos, Op: "not", X: x}, nil
	}
	return p.parseComparison()
}

func (p *codeParser) parseComparison() (model.Expr, error) {
	left, err := p.parseAdditive()
	if err != nil {
		return nil, err
	}
	for {
		var op string
		pos := p.cur().pos
		// `x not in y` is a single comparison-level operator, equivalent to
		// `not (x in y)` and with the same precedence as `in`.
		if p.cur().kind == tokNot && p.peek(1).kind == tokIn {
			p.advance() // 'not'
			p.advance() // 'in'
			op = "not in"
		} else {
			switch p.cur().kind {
			case tokEq:
				op = "=="
			case tokNeq:
				op = "!="
			case tokLt:
				op = "<"
			case tokGt:
				op = ">"
			case tokLe:
				op = "<="
			case tokGe:
				op = ">="
			case tokIn:
				op = "in"
			default:
				return left, nil
			}
			p.advance()
		}
		right, err := p.parseAdditive()
		if err != nil {
			return nil, err
		}
		left = &model.Binary{Pos: pos, Op: op, L: left, R: right}
	}
}

func (p *codeParser) parseAdditive() (model.Expr, error) {
	left, err := p.parseMultiplicative()
	if err != nil {
		return nil, err
	}
	for {
		var op string
		switch p.cur().kind {
		case tokPlus:
			op = "+"
		case tokMinus:
			op = "-"
		default:
			return left, nil
		}
		pos := p.advance().pos
		right, err := p.parseMultiplicative()
		if err != nil {
			return nil, err
		}
		left = &model.Binary{Pos: pos, Op: op, L: left, R: right}
	}
}

func (p *codeParser) parseMultiplicative() (model.Expr, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		var op string
		switch p.cur().kind {
		case tokStar:
			op = "*"
		case tokSlash:
			op = "/"
		case tokPercent:
			op = "%"
		default:
			return left, nil
		}
		pos := p.advance().pos
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = &model.Binary{Pos: pos, Op: op, L: left, R: right}
	}
}

func (p *codeParser) parseUnary() (model.Expr, error) {
	// Allow a newline after a binary operator (e.g. `a +\n  b`).
	for p.cur().kind == tokNewline {
		p.advance()
	}
	if p.cur().kind == tokMinus {
		pos := p.advance().pos
		x, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &model.Unary{Pos: pos, Op: "-", X: x}, nil
	}
	return p.parsePostfix()
}

func (p *codeParser) parsePostfix() (model.Expr, error) {
	x, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	return p.parsePostfixTail(x)
}

func (p *codeParser) parsePostfixTail(x model.Expr) (model.Expr, error) {
	for {
		switch p.cur().kind {
		case tokNewline, tokSemi: // a separator terminates an expression
			return x, nil
		case tokLParen: // call
			pos := p.advance().pos
			args, err := p.parseArgs()
			if err != nil {
				return nil, err
			}
			x = &model.Call{Pos: pos, Fn: x, Args: args}
		case tokLBracket: // index or slice
			pos := p.advance().pos
			lo, hi, isSlice, err := p.parseIndex()
			if err != nil {
				return nil, err
			}
			nd := &model.Index{Pos: pos, X: x, IsSlice: isSlice}
			if isSlice {
				nd.Lo, nd.Hi = lo, hi
			} else {
				nd.Index = lo
			}
			x = nd
		case tokDot: // qualified `.field` — must not be an assignment target issue
			p.advance()
			f, err := p.expect(tokField, "a field name after '.'")
			if err != nil {
				return nil, err
			}
			x = &model.Select{Pos: f.pos, X: x, Name: f.text}
		case tokField: // method on receiver (e.g. `a.append`)
			f := p.advance()
			x = &model.Select{Pos: f.pos, X: x, Name: f.text}
		default:
			return x, nil
		}
	}
}

// parseArgs parses a parenthesised argument list (the opening '(' was consumed).
func (p *codeParser) parseArgs() ([]model.Expr, error) {
	var args []model.Expr
	if p.cur().kind == tokRParen {
		p.advance()
		return args, nil
	}
	for {
		e, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		args = append(args, e)
		if p.cur().kind == tokComma {
			p.advance()
			continue
		}
		break
	}
	if _, err := p.expect(tokRParen, "')'"); err != nil {
		return nil, err
	}
	return args, nil
}

// parseIndex parses the contents of a `[...]` access after the opening '[' was
// consumed. It returns (lo, hi, isSlice): lo is the index (or slice lower
// bound), hi the slice upper bound (nil when absent), and isSlice whether the
// access is a slice (`a[i:j]`, `a[:j]`, `a[i:]`, `a[:]`) rather than a single
// index `a[i]`.
func (p *codeParser) parseIndex() (lo, hi model.Expr, isSlice bool, err error) {
	if p.cur().kind == tokColon {
		// `[:hi]` / `[:]`
		p.advance()
		isSlice = true
		if p.cur().kind == tokRBracket {
			p.advance()
			return nil, nil, true, nil
		}
		hi, err = p.parseExpr()
		if err != nil {
			return nil, nil, false, err
		}
		if _, err = p.expect(tokRBracket, "']'"); err != nil {
			return nil, nil, false, err
		}
		return nil, hi, true, nil
	}
	lo, err = p.parseExpr()
	if err != nil {
		return nil, nil, false, err
	}
	switch p.cur().kind {
	case tokColon:
		p.advance()
		isSlice = true
		if p.cur().kind == tokRBracket {
			p.advance()
			return lo, nil, true, nil
		}
		hi, err = p.parseExpr()
		if err != nil {
			return nil, nil, false, err
		}
		if _, err = p.expect(tokRBracket, "']'"); err != nil {
			return nil, nil, false, err
		}
		return lo, hi, true, nil
	case tokRBracket:
		p.advance()
		return lo, nil, false, nil
	default:
		return nil, nil, false, parseTokErrorf(p.cur().pos, p.cur().text, "expected ']'")
	}
}

// parsePrimary parses an atomic expression.
func (p *codeParser) parsePrimary() (model.Expr, error) {
	// Leading newlines are only significant at statement level (the statement
	// loop consumes them); here they may appear after `(`/`,`/an operator, where
	// they are insignificant whitespace.
	for p.cur().kind == tokNewline {
		p.advance()
	}
	t := p.cur()
	switch t.kind {
	case tokNumber:
		p.advance()
		return numberLit(t)
	case tokString:
		t := p.advance()
		if t.parts != nil {
			return &model.StrInterp{Pos: t.pos, Parts: t.parts}, nil
		}
		return &model.StrLit{Pos: t.pos, Val: t.text}, nil
	case tokTrue:
		p.advance()
		return &model.BoolLit{Pos: t.pos, Val: true}, nil
	case tokFalse:
		p.advance()
		return &model.BoolLit{Pos: t.pos, Val: false}, nil
	case tokNone:
		p.advance()
		return &model.NoneLit{Pos: t.pos}, nil
	case tokObject:
		p.advance()
		return &model.ObjectLit{Pos: t.pos}, nil
	case tokIdent:
		p.advance()
		return &model.Ident{Pos: t.pos, Name: t.text}, nil
	case tokDot: // a bare `.`: the object in whose context this snippet runs.
		p.advance()
		return &model.DotSelf{Pos: t.pos}, nil
	case tokField:
		p.advance()
		return &model.FieldRef{Pos: t.pos, Name: t.text}, nil
	case tokIf, tokElse, tokFor, tokIn, tokBreak, tokContinue, tokReturn:
		return nil, parseTokErrorf(t.pos, t.text, "unexpected keyword %q in expression", t.text)
	case tokLBracket: // array literal `[e1, e2, ...]`
		p.advance()
		return p.parseArrayLit(t.pos)
	case tokLParen:
		p.advance()
		e, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(tokRParen, "')'"); err != nil {
			return nil, err
		}
		return e, nil
	default:
		return nil, parseTokErrorf(t.pos, t.text, "unexpected token %q in expression", t.text)
	}
}

// ternaryTail applies the `cond ? a : b` operator, which binds loosest, when a
// `?` follows the current expression.
func (p *codeParser) ternaryTail(cond model.Expr) (model.Expr, error) {
	if p.isStmtBoundary() {
		return cond, nil
	}
	if p.cur().kind != tokQuestion {
		return cond, nil
	}
	pos := p.advance().pos
	a, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokColon, "':' for the ternary's else branch"); err != nil {
		return nil, err
	}
	b, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	return &model.Ternary{Pos: pos, Cond: cond, A: a, B: b}, nil
}

// parseArrayLit parses an array literal `[...]` whose opening '[' was consumed.
func (p *codeParser) parseArrayLit(pos model.Pos) (model.Expr, error) {
	var elems []model.Expr
	if p.cur().kind == tokRBracket {
		p.advance()
		return &model.ArrayLit{Pos: pos, Elems: elems}, nil
	}
	for {
		e, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		elems = append(elems, e)
		if p.cur().kind == tokComma {
			p.advance()
			continue
		}
		break
	}
	if _, err := p.expect(tokRBracket, "']'"); err != nil {
		return nil, err
	}
	return &model.ArrayLit{Pos: pos, Elems: elems}, nil
}

// numberLit converts a number token's text into an IntLit or FloatLit.
func numberLit(t token) (model.Expr, error) {
	text := t.text
	if strings.ContainsAny(text, ".eE") {
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, parseTokErrorf(t.pos, text, "invalid float literal %q", text)
		}
		return &model.FloatLit{Pos: t.pos, Val: f}, nil
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return nil, parseTokErrorf(t.pos, text, "invalid integer literal %q", text)
	}
	return &model.IntLit{Pos: t.pos, Val: n}, nil
}
