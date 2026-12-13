package parser

import (
	"strings"
	"testing"

	"github.com/gremour/grife/model"
)

// parseOne parses a code fragment and returns the first statement's expression.
func parseOne(t *testing.T, src string) model.Expr {
	t.Helper()
	prog, err := ParseProgram(src, model.Pos{File: "test.grife", Line: 1, Col: 1})
	if err != nil {
		t.Fatalf("ParseProgram(%q) error: %v", src, err)
	}
	if len(prog.Body) != 1 {
		t.Fatalf("ParseProgram(%q) produced %d statements, want 1", src, len(prog.Body))
	}
	st, ok := prog.Body[0].(*model.ExprStmt)
	if !ok {
		t.Fatalf("ParseProgram(%q): first stmt is %T, want ExprStmt", src, prog.Body[0])
	}
	return st.X
}

func TestParseArithmeticPrecedence(t *testing.T) {
	// 2 + 3 * 4  ->  + (2, *(3,4))
	x := parseOne(t, "2 + 3 * 4")
	bin, ok := x.(*model.Binary)
	if !ok || bin.Op != "+" {
		t.Fatalf("expected Binary '+', got %#v", x)
	}
	if _, ok := bin.L.(*model.IntLit); !ok {
		t.Fatalf("left of '+' should be IntLit, got %T", bin.L)
	}
	right, ok := bin.R.(*model.Binary)
	if !ok || right.Op != "*" {
		t.Fatalf("right of '+' should be Binary '*', got %#v", bin.R)
	}
}

func TestParseTernary(t *testing.T) {
	x := parseOne(t, `a > b ? "big" : "small"`)
	tern, ok := x.(*model.Ternary)
	if !ok {
		t.Fatalf("expected Ternary, got %T", x)
	}
	if _, ok := tern.Cond.(*model.Binary); !ok {
		t.Fatalf("ternary cond should be Binary, got %T", tern.Cond)
	}
	if _, ok := tern.A.(*model.StrLit); !ok {
		t.Fatalf("ternary A should be StrLit, got %T", tern.A)
	}
	if _, ok := tern.B.(*model.StrLit); !ok {
		t.Fatalf("ternary B should be StrLit, got %T", tern.B)
	}
}

func TestParseCallAndMethod(t *testing.T) {
	x := parseOne(t, `float(7) / float(2)`)
	bin, ok := x.(*model.Binary)
	if !ok || bin.Op != "/" {
		t.Fatalf("expected Binary '/', got %#v", x)
	}
	call, ok := bin.L.(*model.Call)
	if !ok {
		t.Fatalf("left should be Call, got %T", bin.L)
	}
	if id, ok := call.Fn.(*model.Ident); !ok || id.Name != "float" {
		t.Fatalf("call fn should be Ident 'float', got %#v", call.Fn)
	}

	// method call: `.tags.append("warm")`
	y := parseOne(t, `.tags.append("warm")`)
	call2, ok := y.(*model.Call)
	if !ok {
		t.Fatalf("expected Call, got %T", y)
	}
	sel, ok := call2.Fn.(*model.Select)
	if !ok {
		t.Fatalf("method fn should be Select, got %T", call2.Fn)
	}
	if sel.Name != "append" {
		t.Fatalf("method name should be 'append', got %q", sel.Name)
	}
	if _, ok := sel.X.(*model.FieldRef); !ok {
		t.Fatalf("method receiver should be FieldRef, got %T", sel.X)
	}
}

func TestParseFieldArithmetic(t *testing.T) {
	x := parseOne(t, `.knives + .forks`)
	bin, ok := x.(*model.Binary)
	if !ok || bin.Op != "+" {
		t.Fatalf("expected Binary '+', got %#v", x)
	}
	if _, ok := bin.L.(*model.FieldRef); !ok {
		t.Fatalf("left should be FieldRef, got %T", bin.L)
	}
	if _, ok := bin.R.(*model.FieldRef); !ok {
		t.Fatalf("right should be FieldRef, got %T", bin.R)
	}
}

func TestParseIndexAndSlice(t *testing.T) {
	x := parseOne(t, `kitchen.stock["forks"]`)
	idx, ok := x.(*model.Index)
	if !ok {
		t.Fatalf("expected Index, got %T", x)
	}
	if idx.IsSlice {
		t.Fatalf("expected non-slice index")
	}
	if _, ok := idx.X.(*model.Select); !ok {
		t.Fatalf("index base should be Select, got %T", idx.X)
	}
	if _, ok := idx.Index.(*model.StrLit); !ok {
		t.Fatalf("index expression should be StrLit, got %T", idx.Index)
	}

	// slice: a[1:3]
	sl := parseOne(t, `a[1:3]`)
	isl, ok := sl.(*model.Index)
	if !ok || !isl.IsSlice {
		t.Fatalf("expected slice Index, got %#v", sl)
	}
	if isl.Lo == nil || isl.Hi == nil {
		t.Fatalf("slice should have both bounds, got %#v", isl)
	}

	// open slice: a[:3]
	open := parseOne(t, `a[:3]`)
	iop, ok := open.(*model.Index)
	if !ok || !iop.IsSlice {
		t.Fatalf("expected open slice Index, got %#v", open)
	}
	if iop.Lo != nil {
		t.Fatalf("a[:3] should have nil Lo, got %#v", iop.Lo)
	}
}

func TestParseArrayLit(t *testing.T) {
	x := parseOne(t, `[1, 2, 3]`)
	arr, ok := x.(*model.ArrayLit)
	if !ok {
		t.Fatalf("expected ArrayLit, got %T", x)
	}
	if len(arr.Elems) != 3 {
		t.Fatalf("array len = %d, want 3", len(arr.Elems))
	}
}

func TestParseAssignmentAndDecl(t *testing.T) {
	// `=` is a single operator: `x = 1` declares a new local (or assigns an
	// existing one); both become a plain Assign (Op "").
	prog, err := ParseProgram(`x = 1
x = x + 1
.note = "h"`, model.Pos{File: "t", Line: 1})
	if err != nil {
		t.Fatalf("ParseProgram: %v", err)
	}
	if len(prog.Body) != 3 {
		t.Fatalf("expected 3 statements, got %d", len(prog.Body))
	}
	decl, ok := prog.Body[0].(*model.Assign)
	if !ok || decl.Op != "" {
		t.Fatalf("stmt0 should be a plain Assign, got %#v", prog.Body[0])
	}
	if _, ok := decl.Target.(*model.Ident); !ok {
		t.Fatalf("stmt0 target should be Ident, got %T", decl.Target)
	}
	assign, ok := prog.Body[1].(*model.Assign)
	if !ok || assign.Op != "" {
		t.Fatalf("stmt1 should be a plain Assign, got %#v", prog.Body[1])
	}
	if _, ok := assign.Target.(*model.Ident); !ok {
		t.Fatalf("stmt1 target should be Ident, got %T", assign.Target)
	}
	fieldAssign, ok := prog.Body[2].(*model.Assign)
	if !ok {
		t.Fatalf("stmt2 should be Assign, got %#v", prog.Body[2])
	}
	if _, ok := fieldAssign.Target.(*model.FieldRef); !ok {
		t.Fatalf("stmt2 target should be FieldRef, got %T", fieldAssign.Target)
	}
}

func TestParseIndexSetLvalue(t *testing.T) {
	// `obj["k"] = v` / `arr[i] = v` are valid mutation targets.
	prog, err := ParseProgram(`stock["a"] = 1
arr[0] = 2`, model.Pos{File: "t", Line: 1})
	if err != nil {
		t.Fatalf("ParseProgram: %v", err)
	}
	if len(prog.Body) != 2 {
		t.Fatalf("expected 2 statements, got %d", len(prog.Body))
	}
	for i, st := range prog.Body {
		as, ok := st.(*model.Assign)
		if !ok || as.Op != "" {
			t.Fatalf("stmt%d should be a plain Assign, got %T", i, st)
		}
		if _, ok := as.Target.(*model.Index); !ok {
			t.Fatalf("stmt%d target should be Index, got %T", i, as.Target)
		}
	}
}

func TestParseNonLvalueAssignment(t *testing.T) {
	// `a+b = 3` must be a pointed error, not a misleading "unexpected token".
	for _, src := range []string{`a + b = 3`, `f() = 3`} {
		_, err := ParseProgram(src, model.Pos{File: "t", Line: 1})
		if err == nil {
			t.Fatalf("ParseProgram(%q): expected a non-lvalue error", src)
		}
		if !strings.Contains(err.Error(), "non-lvalue") {
			t.Fatalf("ParseProgram(%q) error = %q, want it to contain %q", src, err.Error(), "non-lvalue")
		}
	}
}

func TestParseObjectKeyword(t *testing.T) {
	x := parseOne(t, `object`)
	if _, ok := x.(*model.ObjectLit); !ok {
		t.Fatalf("expected ObjectLit, got %T", x)
	}
}

func TestParseStringEscapes(t *testing.T) {
	x := parseOne(t, `"Use \{ these \} literally."`)
	s, ok := x.(*model.StrLit)
	if !ok {
		t.Fatalf("expected StrLit, got %T", x)
	}
	if s.Val != "Use { these } literally." {
		t.Fatalf("string = %q, want 'Use { these } literally.'", s.Val)
	}
}

func TestParseStringEOLFolding(t *testing.T) {
	// Raw (default): physical EOLs are preserved verbatim, including blank lines.
	// Multistring (`m"..."`): a single EOL -> space, a blank line -> one EOL.
	// Explicit `\n` stays a hard break in both modes.
	cases := []struct{ src, want string }{
		{"\"a\nb\"", "a\nb"},
		{"\"a\n\nb\"", "a\n\nb"},
		{"m\"a\nb\"", "a b"},
		{"m\"a\n\nb\"", "a\nb"},
		{"\"x\\ny\"", "x\ny"},
	}
	for _, tc := range cases {
		x := parseOne(t, tc.src)
		s, ok := x.(*model.StrLit)
		if !ok {
			t.Fatalf("parseOne(%q): expected StrLit, got %T", tc.src, x)
		}
		if s.Val != tc.want {
			t.Fatalf("parseOne(%q).Val = %q, want %q", tc.src, s.Val, tc.want)
		}
	}
}

func TestParseMultistringEOLFolding(t *testing.T) {
	// Fold only trims trailing whitespace, skips continuation indentation and
	// collapses runs of blank lines — mirroring the data-layer foldEOLs.
	x := parseOne(t, "m\"line one\n    line two\n\n\n    line three\"")
	s, ok := x.(*model.StrLit)
	if !ok {
		t.Fatalf("expected StrLit, got %T", x)
	}
	if s.Val != "line one line two\nline three" {
		t.Fatalf("folded = %q, want 'line one line two\\nline three'", s.Val)
	}
}

func TestParseMultistringSingleQuote(t *testing.T) {
	// The `m` prefix works with the single-quote delimiter too, and raw text may
	// contain double quotes untouched.
	x := parseOne(t, "m'one\ntwo'")
	s, ok := x.(*model.StrLit)
	if !ok {
		t.Fatalf("expected StrLit, got %T", x)
	}
	if s.Val != "one two" {
		t.Fatalf("folded = %q, want 'one two'", s.Val)
	}
}

func TestParseInterpolatedString(t *testing.T) {
	// `"a{expr}b"` splits into literal text and embedded-expression parts.
	x := parseOne(t, `"Hello {name}!"`)
	si, ok := x.(*model.StrInterp)
	if !ok {
		t.Fatalf("expected StrInterp, got %T", x)
	}
	if len(si.Parts) != 3 {
		t.Fatalf("got %d parts, want 3", len(si.Parts))
	}
	if si.Parts[0].Text != "Hello " || si.Parts[0].Expr != nil {
		t.Fatalf("part 0 = %+v, want literal 'Hello '", si.Parts[0])
	}
	if si.Parts[1].Expr == nil {
		t.Fatalf("part 1 should be an interpolation expression")
	}
	if id, ok := si.Parts[1].Expr.(*model.Ident); !ok || id.Name != "name" {
		t.Fatalf("part 1 expr = %#v, want Ident 'name'", si.Parts[1].Expr)
	}
	if si.Parts[2].Text != "!" || si.Parts[2].Expr != nil {
		t.Fatalf("part 2 = %+v, want literal '!'", si.Parts[2])
	}
}

func TestParseInterpolatedStringMethodCall(t *testing.T) {
	// The case from the stdlib: `"{exits.join(", ")}"` must parse — the inner
	// quoted string inside the interpolation must not break the brace matching.
	x := parseOne(t, "\"{exits.join(\", \")}\"")
	si, ok := x.(*model.StrInterp)
	if !ok {
		t.Fatalf("expected StrInterp, got %T", x)
	}
	if len(si.Parts) != 1 || si.Parts[0].Expr == nil {
		t.Fatalf("unexpected parts: %+v", si.Parts)
	}
	call, ok := si.Parts[0].Expr.(*model.Call)
	if !ok {
		t.Fatalf("interp expr should be a Call, got %T", si.Parts[0].Expr)
	}
	sel, ok := call.Fn.(*model.Select)
	if !ok || sel.Name != "join" {
		t.Fatalf("call fn should be Select 'join', got %#v", call.Fn)
	}
}

func TestParseSingleQuoteString(t *testing.T) {
	// `'...'` is an interchangeable string delimiter; `\'` escapes a quote.
	x := parseOne(t, `'it\'s'`)
	s, ok := x.(*model.StrLit)
	if !ok {
		t.Fatalf("expected StrLit, got %T", x)
	}
	if s.Val != "it's" {
		t.Fatalf("single-quoted string = %q, want \"it's\"", s.Val)
	}
}

func TestParseSingleQuoteInterpolation(t *testing.T) {
	// Alternate quotes let an inner string avoid the outer delimiter conflict:
	// `"{exits.join(', ')}"` parses just like the double-quote version.
	x := parseOne(t, "\"v={exits.join(', ')}\"")
	si, ok := x.(*model.StrInterp)
	if !ok {
		t.Fatalf("expected StrInterp, got %T", x)
	}
	if len(si.Parts) != 2 || si.Parts[1].Expr == nil {
		t.Fatalf("unexpected parts: %+v", si.Parts)
	}
	if _, ok := si.Parts[1].Expr.(*model.Call); !ok {
		t.Fatalf("interp expr should be a Call, got %T", si.Parts[1].Expr)
	}
}

func TestParseBlockStatement(t *testing.T) {
	prog, err := ParseProgram(`{ a = 1 }`, model.Pos{File: "t", Line: 1})
	if err != nil {
		t.Fatalf("ParseProgram: %v", err)
	}
	if len(prog.Body) != 1 {
		t.Fatalf("expected 1 statement, got %d", len(prog.Body))
	}
	if _, ok := prog.Body[0].(*model.BlockStmt); !ok {
		t.Fatalf("expected BlockStmt, got %T", prog.Body[0])
	}
}

func TestParseUnaryMinus(t *testing.T) {
	x := parseOne(t, `-4`)
	un, ok := x.(*model.Unary)
	if !ok || un.Op != "-" {
		t.Fatalf("expected Unary '-', got %#v", x)
	}
	if _, ok := un.X.(*model.IntLit); !ok {
		t.Fatalf("unary operand should be IntLit, got %T", un.X)
	}
}

func TestParseLogicalWords(t *testing.T) {
	x := parseOne(t, `.knives > 0 and .forks > 0`)
	and, ok := x.(*model.Binary)
	if !ok || and.Op != "and" {
		t.Fatalf("expected Binary 'and', got %#v", x)
	}
	y := parseOne(t, `not a == b`)
	if _, ok := y.(*model.Unary); !ok {
		t.Fatalf("expected Unary for 'not', got %T", y)
	}
}

// TestParseCodeErrorIsParseError confirms that errors from the code-layer
// parser share the one *ParseError type used by the declarative layer, so a
// caller can render them Rust-style via a single code path.
func TestParseCodeErrorIsParseError(t *testing.T) {
	_, err := ParseProgram(`a + (1`, model.Pos{File: "snippet.grife", Line: 7, Col: 5})
	if err == nil {
		t.Fatalf("expected an error, got nil")
	}
	pe, ok := err.(*ParseError)
	if !ok {
		t.Fatalf("expected *ParseError, got %T", err)
	}
	if pe.Pos.File != "snippet.grife" || pe.Pos.Line != 7 {
		t.Fatalf("error position = %+v, want snippet.grife:7", pe.Pos)
	}
	out := renderError(pe, "a + (1")
	if !strings.Contains(out, "--> snippet.grife:") {
		t.Fatalf("renderError output should carry the source location, got:\n%s", out)
	}
}

// parseProg parses a code fragment and returns the whole program (for tests
// with several statements).
func parseProg(t *testing.T, src string) *model.Program {
	t.Helper()
	prog, err := ParseProgram(src, model.Pos{File: "test.grife", Line: 1, Col: 1})
	if err != nil {
		t.Fatalf("ParseProgram(%q) error: %v", src, err)
	}
	return prog
}

func TestParseIfElse(t *testing.T) {
	prog := parseProg(t, `if count == 1 {
    return "one item"
} else {
    str(count) + " items"
}`)
	if len(prog.Body) != 1 {
		t.Fatalf("expected 1 statement, got %d", len(prog.Body))
	}
	iff, ok := prog.Body[0].(*model.If)
	if !ok {
		t.Fatalf("expected If, got %T", prog.Body[0])
	}
	if _, ok := iff.Cond.(*model.Binary); !ok {
		t.Fatalf("if cond should be Binary, got %T", iff.Cond)
	}
	if len(iff.Body) != 1 {
		t.Fatalf("if body has %d stmts, want 1 (return is one stmt)", len(iff.Body))
	}
	if _, ok := iff.Body[0].(*model.Return); !ok {
		t.Fatalf("if body[0] should be Return, got %T", iff.Body[0])
	}
	if len(iff.Else) != 1 {
		t.Fatalf("else body has %d stmts, want 1", len(iff.Else))
	}
}

func TestParseIfNoElse(t *testing.T) {
	prog := parseProg(t, `if x == 3 { break }`)
	iff, ok := prog.Body[0].(*model.If)
	if !ok {
		t.Fatalf("expected If, got %T", prog.Body[0])
	}
	if iff.Else != nil {
		t.Fatalf("expected nil else, got %#v", iff.Else)
	}
}

func TestParseForInArray(t *testing.T) {
	prog := parseProg(t, `for p in .prices {
    sum = sum + p
    count = count + 1
}`)
	fo, ok := prog.Body[0].(*model.ForIn)
	if !ok {
		t.Fatalf("expected ForIn, got %T", prog.Body[0])
	}
	if fo.Var != "p" {
		t.Fatalf("loop var = %q, want 'p'", fo.Var)
	}
	if _, ok := fo.Seq.(*model.FieldRef); !ok {
		t.Fatalf("seq should be FieldRef, got %T", fo.Seq)
	}
	if len(fo.Body) != 2 {
		t.Fatalf("for body has %d stmts, want 2", len(fo.Body))
	}
}

func TestParseForInInt(t *testing.T) {
	prog := parseProg(t, `for x in 10 { s = s + str(x) }`)
	fo, ok := prog.Body[0].(*model.ForIn)
	if !ok {
		t.Fatalf("expected ForIn, got %T", prog.Body[0])
	}
	if fo.Var != "x" {
		t.Fatalf("loop var = %q, want 'x'", fo.Var)
	}
	if _, ok := fo.Seq.(*model.IntLit); !ok {
		t.Fatalf("seq should be IntLit, got %T", fo.Seq)
	}
}

func TestParseForCond(t *testing.T) {
	prog := parseProg(t, `for i > 0 {
    out = out + str(i)
    i = i - 1
}`)
	fo, ok := prog.Body[0].(*model.ForCond)
	if !ok {
		t.Fatalf("expected ForCond, got %T", prog.Body[0])
	}
	if _, ok := fo.Cond.(*model.Binary); !ok {
		t.Fatalf("for cond should be Binary, got %T", fo.Cond)
	}
	if len(fo.Body) != 2 {
		t.Fatalf("for body has %d stmts, want 2", len(fo.Body))
	}
}

func TestParseForCondParens(t *testing.T) {
	prog := parseProg(t, `for (i < 10) { break }`)
	if _, ok := prog.Body[0].(*model.ForCond); !ok {
		t.Fatalf("expected ForCond, got %T", prog.Body[0])
	}
}

func TestParseBreakContinueReturn(t *testing.T) {
	prog := parseProg(t, `for x in 10 {
    if x == 3 { break }
    if x == 5 { continue }
    return x
}`)
	if len(prog.Body) != 1 {
		t.Fatalf("expected 1 statement, got %d", len(prog.Body))
	}
	fo, ok := prog.Body[0].(*model.ForIn)
	if !ok {
		t.Fatalf("expected ForIn, got %T", prog.Body[0])
	}
	if len(fo.Body) != 3 {
		t.Fatalf("for body has %d stmts, want 3", len(fo.Body))
	}
	// body[0] = if with break inside
	iff0, ok := fo.Body[0].(*model.If)
	if !ok {
		t.Fatalf("body[0] should be If, got %T", fo.Body[0])
	}
	if br, ok := iff0.Body[0].(*model.Break); !ok {
		t.Fatalf("break inside if body[0] should be Break, got %T (%#v)", iff0.Body[0], br)
	}
	// body[1] = if with continue inside
	iff1, ok := fo.Body[1].(*model.If)
	if !ok {
		t.Fatalf("body[1] should be If, got %T", fo.Body[1])
	}
	if _, ok := iff1.Body[0].(*model.Continue); !ok {
		t.Fatalf("continue inside if body[0] should be Continue, got %T", iff1.Body[0])
	}
	// body[2] = return
	rt, ok := fo.Body[2].(*model.Return)
	if !ok {
		t.Fatalf("body[2] should be Return, got %T", fo.Body[2])
	}
	if rt.Value == nil {
		t.Fatalf("return should carry a value")
	}
}

func TestParseReturnBare(t *testing.T) {
	prog := parseProg(t, `if done { return }`)
	iff, ok := prog.Body[0].(*model.If)
	if !ok {
		t.Fatalf("expected If, got %T", prog.Body[0])
	}
	rt, ok := iff.Body[0].(*model.Return)
	if !ok {
		t.Fatalf("expected Return, got %T", iff.Body[0])
	}
	if rt.Value != nil {
		t.Fatalf("bare return should have nil Value, got %#v", rt.Value)
	}
}

func TestParseElseIfChain(t *testing.T) {
	prog := parseProg(t, `if a { x = 1 } else if b { x = 2 } else { x = 3 }`)
	iff, ok := prog.Body[0].(*model.If)
	if !ok {
		t.Fatalf("expected If, got %T", prog.Body[0])
	}
	if len(iff.Else) != 1 {
		t.Fatalf("else-if should nest one stmt in Else, got %d", len(iff.Else))
	}
	if _, ok := iff.Else[0].(*model.If); !ok {
		t.Fatalf("Else[0] should be nested If, got %T", iff.Else[0])
	}
	// The deepest nested If should have a concrete else body.
	inner := iff.Else[0].(*model.If)
	if len(inner.Else) != 1 {
		t.Fatalf("nested if should have else body, got %d stmts", len(inner.Else))
	}
}

// TestParseCommentsAndBang ensures `#` line comments and the `!=` operator are
// lexed inside code snippets.
func TestParseCommentsAndBang(t *testing.T) {
	prog := parseProg(t, "if a != b {\n    out = out + \"x\"   # trailing comment\n}\n# full-line comment\na + 1 # end")
	// The trailing `a + 1` after the block is a second statement.
	if len(prog.Body) != 2 {
		t.Fatalf("expected 2 statements, got %d", len(prog.Body))
	}
	iff, ok := prog.Body[0].(*model.If)
	if !ok {
		t.Fatalf("expected If, got %T", prog.Body[0])
	}
	// The `!=` comparison should be present.
	bin, ok := iff.Cond.(*model.Binary)
	if !ok || bin.Op != "!=" {
		t.Fatalf("if cond should be Binary '!=', got %#v", iff.Cond)
	}
	// The assignment inside the if body.
	if len(iff.Body) != 1 {
		t.Fatalf("if body should have 1 stmt, got %d", len(iff.Body))
	}
}

// TestParseSemicolonSeparator ensures `;` separates statements on one line, the
// same way a newline does, and is allowed (even trailing) inside a block.
func TestParseSemicolonSeparator(t *testing.T) {
	prog := parseProg(t, "a = 1; b = a + 2; c = b;")
	if len(prog.Body) != 3 {
		t.Fatalf("expected 3 statements, got %d", len(prog.Body))
	}
	// The last statement must be a plain assignment `c = b`.
	if _, ok := prog.Body[2].(*model.Assign); !ok {
		t.Fatalf("last stmt should be Assign, got %T", prog.Body[2])
	}
	// A trailing semicolon after an expression statement is accepted.
	prog2 := parseProg(t, "a + 1;")
	if len(prog2.Body) != 1 {
		t.Fatalf("trailing semicolon should not add a statement, got %d", len(prog2.Body))
	}
}

// TestParseDotSelf ensures a bare `.` (a dot not followed by a field name, e.g.
// `go.do(.)`) parses as the self-reference expression DotSelf.
func TestParseDotSelf(t *testing.T) {
	x := parseOne(t, `go.do(.)`)
	call, ok := x.(*model.Call)
	if !ok || call.Fn == nil {
		t.Fatalf("expected Call, got %#v", x)
	}
	if len(call.Args) != 1 {
		t.Fatalf("expected 1 argument, got %d", len(call.Args))
	}
	if _, ok := call.Args[0].(*model.DotSelf); !ok {
		t.Fatalf("argument should be DotSelf, got %T", call.Args[0])
	}
}
