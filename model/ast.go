// Package model AST nodes for grife code.
//
// These types describe the parsed shape of code snippets and `=>` function
// bodies: the tree a code-layer parser builds and an interpreter walks. They
// live here (rather than in parser) so that both parser and interpreter can
// share one representation without depending on each other — the interpreter
// consumes an AST and never re-parses source text.
//
// A node always keeps the position it came from, so diagnostics can point back
// at the source even after the raw text is gone.
package model

// Pos is a position in a source file. Line and Col are 1-based; Col may be 0
// when the column is not known. Len is the byte width of the token or construct
// starting at Col (0 when unknown) — used by diagnostics so the caret can
// underline exactly the offending span instead of the rest of the line. It
// mirrors the parser's position concept but lives in model so AST nodes can
// carry it without importing the parser package.
type Pos struct {
	File string
	Line int
	Col  int
	Len  int
}

// Stmt is a statement in a code block's body.
type Stmt interface {
	stmtNode() // marker: only model statements implement Stmt.
}

// Expr is an expression.
type Expr interface {
	exprNode()  // marker: only model expressions implement Expr.
	PosOf() Pos // the source position of the expression's first token.
}

// Program is the root of a parsed code fragment (a snippet body or a `=>`
// function body). It is the value stored alongside the raw source text.
type Program struct {
	Body []Stmt
	// Path is the owner snippet/function path (e.g. `kitchen.desc`), filled in
	// by the parser when the source location is known. It is empty for code
	// built without an owning field. The interpreter uses it to label runtime
	// errors with the field whose code failed. Nested call-town traces are not
	// built yet: a function body carries its own declaration path.
	Path string
}

// --- Expressions ---

// IntLit is an integer literal.
type IntLit struct {
	Pos Pos
	Val int64
}

// FloatLit is a floating-point literal.
type FloatLit struct {
	Pos Pos
	Val float64
}

// StrLit is a non-interpolated quoted string literal.
type StrLit struct {
	Pos Pos
	Val string
}

// StrPart is one component of an interpolated code-layer string `"a{expr}b"`:
// either a run of literal text or an embedded `{ ... }` expression. Exactly one
// of Text / Expr is meaningful.
type StrPart struct {
	Text string // literal text run
	Expr Expr   // interpolation expression; nil when this part is literal text.
}

// StrInterp is an interpolated string literal at the code layer:
// `"a{expr}b{w}c"`. Its literal parts and interpolation expressions are
// evaluated left to right and concatenated in order. Interpolation is evaluated
// in the same environment as the surrounding expression, so it may read locals,
// `.`-fields and call functions.
type StrInterp struct {
	Pos   Pos
	Parts []StrPart
}

// ArrayLit is an array literal `[e1, e2, ...]`.
type ArrayLit struct {
	Pos   Pos
	Elems []Expr
}

// BoolLit is a `true` / `false` literal.
type BoolLit struct {
	Pos Pos
	Val bool
}

// NoneLit is the `none` literal.
type NoneLit struct{ Pos Pos }

// ObjectLit is the `object` keyword: a fresh, empty object-dictionary value.
type ObjectLit struct{ Pos Pos }

// Ident is a bare name: a code-local variable or a global object/function name.
type Ident struct {
	Pos  Pos
	Name string
}

// FieldRef is a `.name` reference: a field of the current object (in whose
// field the snippet appears), or a method-on-value receiver when chained.
type FieldRef struct {
	Pos  Pos
	Name string
}

// DotSelf is a bare `.`: the object in whose context the snippet executes (the
// current base object), used as a value. E.g. a direction verb's `.do` calls
// `go.do(.)` to pass itself as the movement target.
type DotSelf struct {
	Pos Pos
}

// Select is `obj.field`: a qualified field access on an arbitrary expression
// (object). X is the base expression, Name the selected field.
type Select struct {
	Pos  Pos
	X    Expr
	Name string
}

// Unary is a unary operation: `-x` or `not x`. Op is the textual operator.
type Unary struct {
	Pos Pos
	Op  string
	X   Expr
}

// Binary is a binary operation. Op is one of the arithmetic, comparison or
// logical word operators (`+ - * / %`, `== != < > <= >=`, `and or`).
type Binary struct {
	Pos  Pos
	Op   string
	L, R Expr
}

// Ternary is the `cond ? a : b` conditional expression.
type Ternary struct {
	Pos        Pos
	Cond, A, B Expr
}

// Call is a function/method call: `fn(args...)`. When X is a Select or
// FieldRef the call is a method call on that receiver.
type Call struct {
	Pos  Pos
	Fn   Expr // the callee expression.
	Args []Expr
}

// Index is element access `a[i]` or a slice `a[lo:hi]` (bounds optional).
// When IsSlice is false only Index is set; when IsSlice is true the bounds Lo
// and Hi are used (a nil bound means "absent" for `a[:hi]` / `a[lo:]` / `a[:]`).
type Index struct {
	Pos     Pos
	X       Expr
	Index   Expr // single index; meaningful only when !IsSlice.
	Lo, Hi  Expr // slice bounds; meaningful only when IsSlice. Either may be nil.
	IsSlice bool
}

// --- Statements ---

// ExprStmt evaluates and discards an expression's value (the last one yields
// the snippet's result via the interpreter's trailing-value rule).
type ExprStmt struct {
	Pos Pos
	X   Expr
}

// BlockStmt is a `{ ... }` group of statements, introducing a child scope.
type BlockStmt struct {
	Pos  Pos
	Body []Stmt
}

// If is `if (cond) { ... } [else { ... }]`. Else holds the else-branch body; it
// is nil when there is no else clause.
type If struct {
	Pos  Pos
	Cond Expr
	Body []Stmt
	Else []Stmt
}

// ForIn is the iteration loop `for x in seq { ... }`. x is a fresh local bound
// to each element (array), key (dictionary) or counter (integer) of seq.
type ForIn struct {
	Pos  Pos
	Var  string
	Seq  Expr
	Body []Stmt
}

// ForCond is the condition-controlled loop `for cond { ... }` (a "while"
// loop); the condition is evaluated before each iteration.
type ForCond struct {
	Pos  Pos
	Cond Expr
	Body []Stmt
}

// Break is the `break` statement that stops the innermost loop.
type Break struct{ Pos Pos }

// Continue is the `continue` statement that jumps to the next loop iteration.
type Continue struct{ Pos Pos }

// Return is the `return` statement. Value is nil for a bare `return`.
type Return struct {
	Pos   Pos
	Value Expr
}

// Assign is an assignment, a compound assignment or an increment/decrement.
// For a local-var Ident target a plain `=` both declares a new binding and
// mutates an existing one (Python-style). FieldRef/Select/Index targets write
// object fields or array/dict slots (creating them if absent).
//
// Op distinguishes the plain ops from the update operators:
//
//	""          plain  `=`
//	"+=", "-=", "*=", "/="  compound assignment, with Value as the RHS
//	"++", "--"              increment/decrement; Value is nil, no value returned
type Assign struct {
	Pos    Pos
	Target Expr
	Value  Expr
	Op     string
}

// Marker and position implementations keep the AST sealed to these types.
func (*IntLit) exprNode()    {}
func (*FloatLit) exprNode()  {}
func (*StrLit) exprNode()    {}
func (*StrInterp) exprNode() {}
func (*ArrayLit) exprNode()  {}
func (*BoolLit) exprNode()   {}
func (*NoneLit) exprNode()   {}
func (*ObjectLit) exprNode() {}
func (*Ident) exprNode()     {}
func (*FieldRef) exprNode()  {}
func (*DotSelf) exprNode()   {}
func (*Select) exprNode()    {}
func (*Unary) exprNode()     {}
func (*Binary) exprNode()    {}
func (*Ternary) exprNode()   {}
func (*Call) exprNode()      {}
func (*Index) exprNode()     {}

func (n *IntLit) PosOf() Pos    { return n.Pos }
func (n *FloatLit) PosOf() Pos  { return n.Pos }
func (n *StrLit) PosOf() Pos    { return n.Pos }
func (n *StrInterp) PosOf() Pos { return n.Pos }
func (n *ArrayLit) PosOf() Pos  { return n.Pos }
func (n *BoolLit) PosOf() Pos   { return n.Pos }
func (n *NoneLit) PosOf() Pos   { return n.Pos }
func (n *ObjectLit) PosOf() Pos { return n.Pos }
func (n *Ident) PosOf() Pos     { return n.Pos }
func (n *FieldRef) PosOf() Pos  { return n.Pos }
func (n *DotSelf) PosOf() Pos   { return n.Pos }
func (n *Select) PosOf() Pos    { return n.Pos }
func (n *Unary) PosOf() Pos     { return n.Pos }
func (n *Binary) PosOf() Pos    { return n.Pos }
func (n *Ternary) PosOf() Pos   { return n.Pos }
func (n *Call) PosOf() Pos      { return n.Pos }
func (n *Index) PosOf() Pos     { return n.Pos }

func (*ExprStmt) stmtNode()  {}
func (*BlockStmt) stmtNode() {}
func (*If) stmtNode()        {}
func (*ForIn) stmtNode()     {}
func (*ForCond) stmtNode()   {}
func (*Break) stmtNode()     {}
func (*Continue) stmtNode()  {}
func (*Return) stmtNode()    {}
func (*Assign) stmtNode()    {}
