// Static analysis of the code layer.
//
// ParseProgram builds an AST but deliberately does not look for semantic
// problems: syntax and semantics are two passes of the same code-layer parse
// (see architecture.md, "Code layer: the parser/interpreter boundary for
// errors"). This file is the semantic pass. It walks a parsed Program and
// reports errors only where it can *prove* a violation from statically-known
// types and names:
//
//   - mixed-type arithmetic / comparisons (4 / 5.0, 4 < 4.5),
//   - `%` with a non-int operand,
//   - heterogeneous array construction / mutation (a literal, `a + b`,
//     `a.append(x)` / `a.insertAt(i, x)`) when the element types are known,
//   - a local binding whose type is fixed at declaration (redeclaring a local
//     with `:` is a parse error; assigning a value of a different known type to
//     an existing local is an error),
//   - in a lazy template snippet (read-only), any object mutation.
//
// What cannot be decided statically (string-named / computed access, unknown
// names, runtime bounds, ...) is left to the interpreter, as documented.
package parser

import (
	"github.com/gremour/grife/model"
)

// stKind is a statically-known primitive type in code-layer analysis.
type stKind uint8

const (
	stUnknown stKind = iota
	stNone
	stInt
	stFloat
	stBool
	stString
	stArray
)

func (k stKind) String() string {
	switch k {
	case stNone:
		return "none"
	case stInt:
		return "int"
	case stFloat:
		return "float"
	case stBool:
		return "bool"
	case stString:
		return "string"
	case stArray:
		return "array"
	default:
		return "unknown"
	}
}

// stype is a statically-known type. For a stArray it also tracks the homogeneous
// element type so array construction and mutation can be checked.
type stype struct {
	kind stKind
	elem stKind // element type, meaningful only when kind == stArray
}

func num(t stype) bool {
	return t.kind == stInt || t.kind == stFloat
}

// codeChecker runs the static analysis, keeping a lexical scope stack of local
// `:`-declared bindings and reporting the first violation only.
type codeChecker struct {
	scopes    []map[string]stype
	lazy      bool            // inside a lazy template snippet: object mutation is an error
	loopDepth int             // nesting of for loops; break/continue require loopDepth > 0
	objects   map[string]bool // global object names (for static lazy-set rejection)
	err       error           // first static error found
}

// isObjectName reports whether name is a *global* name in the state (an object
// or a top-level function), not a local binding shadowed by one. Only meaningful
// when the caller provided the object-name map.
func (c *codeChecker) isObjectName(name string) bool {
	if c.objects == nil {
		return false
	}
	if _, local := c.lookupLocal(name); local {
		return false // a local binding shadows any global object
	}
	return c.objects[name]
}

// isGlobalName reports whether a bare name refers to a global object/function in
// the state. Assigning a value directly to such a name (`kitchen = 10`) is
// forbidden — only their fields may be assigned. A local binding always shadows.
func (c *codeChecker) isGlobalName(name string) bool {
	return c.isObjectName(name)
}

// lookupLocal checks only the current scope chain for a name, without the
// fallback that treats any unresolved name as a possible global object/callable.
func (c *codeChecker) lookupLocal(name string) (stype, bool) {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if t, ok := c.scopes[i][name]; ok {
			return t, true
		}
	}
	return stype{kind: stUnknown}, false
}

// CheckProgram statically checks a parsed code Program and returns the first
// rule violation as a *ParseError, or nil when the program is statically clean.
// lazy indicates the program is the body of a lazy template snippet (read-only)
// rather than an explicit `=>` function body (mutable).
func CheckProgram(prog *model.Program, lazy bool) error {
	return CheckProgramIn(prog, lazy, nil)
}

// CheckProgramIn is CheckProgram with knowledge of the state's object names.
// When objects is non-nil, a `set`/index-write whose first operand is a bare
// name resolvable to a global object is rejected statically in a lazy template
// (mutating the state from a lazy snippet), instead of only at runtime.
func CheckProgramIn(prog *model.Program, lazy bool, objects map[string]bool) error {
	c := &codeChecker{lazy: lazy, objects: objects}
	c.push()
	defer c.pop()
	c.checkStmts(prog.Body)
	return c.err
}

func (c *codeChecker) fail(pos model.Pos, format string, args ...any) {
	if c.err == nil {
		c.err = parseErrorf(pos, format, args...)
	}
}

// -- scope handling --

func (c *codeChecker) push() { c.scopes = append(c.scopes, make(map[string]stype)) }

func (c *codeChecker) pop() { c.scopes = c.scopes[:len(c.scopes)-1] }

func (c *codeChecker) declare(name string, t stype) bool {
	// Declaring a name already bound in the *current* scope is a parse error
	// (Go-style: `total: 1` then `total: 2`).
	cur := c.scopes[len(c.scopes)-1]
	if _, dup := cur[name]; dup {
		return false
	}
	cur[name] = t
	return true
}

func (c *codeChecker) lookup(name string) stype {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if t, ok := c.scopes[i][name]; ok {
			return t
		}
	}
	return stype{kind: stUnknown} // a global object/function/builtin name
}

// -- statements --

func (c *codeChecker) checkStmts(stmts []model.Stmt) {
	for _, s := range stmts {
		if c.err != nil {
			return
		}
		c.checkStmt(s)
	}
}

func (c *codeChecker) checkStmt(s model.Stmt) {
	switch n := s.(type) {
	case *model.ExprStmt:
		c.checkExpr(n.X)
	case *model.BlockStmt:
		c.push()
		c.checkStmts(n.Body)
		c.pop()
	case *model.Assign:
		c.checkAssign(n)
	case *model.If:
		c.checkExpr(n.Cond)
		if c.err != nil {
			return
		}
		c.push()
		c.checkStmts(n.Body)
		c.pop()
		if n.Else != nil {
			c.push()
			c.checkStmts(n.Else)
			c.pop()
		}
	case *model.ForIn:
		c.checkForIn(n)
	case *model.ForCond:
		c.checkExpr(n.Cond)
		if c.err != nil {
			return
		}
		c.loopDepth++
		c.push()
		c.checkStmts(n.Body)
		c.pop()
		c.loopDepth--
	case *model.Return:
		if n.Value != nil {
			c.checkExpr(n.Value)
		}
	case *model.Break:
		if c.loopDepth == 0 {
			c.fail(n.Pos, "break outside a loop")
		}
	case *model.Continue:
		if c.loopDepth == 0 {
			c.fail(n.Pos, "continue outside a loop")
		}
	default:
		// Nothing else carries an expression or a loop context.
	}
}

func (c *codeChecker) checkForIn(n *model.ForIn) {
	seq := c.checkExpr(n.Seq)
	c.push()
	defer c.pop()
	switch seq.kind {
	case stArray:
		c.declare(n.Var, stype{kind: seq.elem})
	case stInt:
		// `for x in 10` iterates x = 0 .. 9 as an int.
		c.declare(n.Var, stype{kind: stInt})
	default:
		// An unknown seq (dict keys, an array by name, a call, ...) leaves x
		// untyped; the whole loop body is checked without that inference.
		c.declare(n.Var, stype{kind: stUnknown})
	}
	if c.err != nil {
		return
	}
	c.loopDepth++
	c.push()
	c.checkStmts(n.Body)
	c.pop()
	c.loopDepth--
}

func (c *codeChecker) checkAssign(n *model.Assign) {
	// In a lazy template snippet no object mutation is allowed: assigning to a
	// `.field` or `obj.field` writes to an object. This also covers `++`/`--`
	// and the compound assignments on object fields.
	if c.lazy {
		switch n.Target.(type) {
		case *model.FieldRef, *model.Select:
			c.fail(n.Pos, "cannot assign to an object field in a lazy template; only explicit `=>` functions may mutate")
			return
		}
	}

	isUpdate := n.Op == "+=" || n.Op == "-=" || n.Op == "*=" || n.Op == "/="

	// `++` / `--` carry no RHS expression to type-check; only the lvalue matters.
	// The lvalue must be a declared local or a field target.
	if n.Op == "++" || n.Op == "--" {
		if ident, ok := n.Target.(*model.Ident); ok {
			if _, declared := c.lookupLocal(ident.Name); !declared {
				c.fail(n.Pos, "cannot %s undeclared local %q", n.Op, ident.Name)
			}
		} else {
			c.checkExpr(n.Target)
		}
		return
	}

	vt := c.checkExpr(n.Value)

	if ident, ok := n.Target.(*model.Ident); ok {
		if isUpdate {
			// Compound ops read the lvalue first, so the local must already exist.
			if _, declared := c.lookupLocal(ident.Name); !declared {
				c.fail(n.Pos, "cannot %s undeclared local %q", n.Op, ident.Name)
			}
			return
		}
		if _, declared := c.lookupLocal(ident.Name); !declared {
			// A fresh local binding (type fixed here) — unless the name is a
			// global object/function, which must never be rebound: only its
			// fields can be assigned (`kitchen.knives = 10`, not `kitchen = 10`).
			if c.isGlobalName(ident.Name) {
				c.fail(n.Pos, "cannot assign a value to the global %q; only its fields can be assigned", ident.Name)
				return
			}
			c.declare(ident.Name, vt)
			return
		}
		// Mutating an existing local: the new value must keep its type.
		cur := c.lookup(ident.Name)
		if cur.kind != stUnknown && vt.kind != stUnknown && vt.kind != stNone &&
			cur.kind != stNone && cur.kind != vt.kind {
			c.fail(n.Pos, "cannot assign a %s to %q which is %s", vt.kind, ident.Name, cur.kind)
		}
		return
	}

	// FieldRef (current-object) / Select (qualified) / Index targets: their type
	// is not statically known, so nothing more to check here.
	c.checkExpr(n.Target)
}

// -- expressions --

// checkExpr infers the statically-known type of e while checking its subtree,
// reporting each violation as it meets it.
func (c *codeChecker) checkExpr(e model.Expr) stype {
	switch n := e.(type) {
	case *model.IntLit:
		return stype{kind: stInt}
	case *model.FloatLit:
		return stype{kind: stFloat}
	case *model.StrLit:
		return stype{kind: stString}
	case *model.StrInterp:
		for _, part := range n.Parts {
			if part.Expr != nil {
				c.checkExpr(part.Expr)
			}
		}
		return stype{kind: stString}
	case *model.BoolLit:
		return stype{kind: stBool}
	case *model.NoneLit:
		return stype{kind: stNone}
	case *model.ObjectLit:
		// The `object` keyword allocates a new world object — a state mutation.
		if c.lazy {
			c.fail(n.Pos, "cannot create an object in a lazy template; only explicit `=>` functions may mutate")
		}
		return stype{kind: stUnknown}
	case *model.ArrayLit:
		return c.checkArray(n)
	case *model.Ident:
		return c.lookup(n.Name)
	case *model.FieldRef:
		return stype{kind: stUnknown}
	case *model.Select:
		c.checkExpr(n.X)
		return stype{kind: stUnknown}
	case *model.Unary:
		return c.checkUnary(n)
	case *model.Binary:
		return c.checkBinary(n)
	case *model.Ternary:
		return c.checkTernary(n)
	case *model.Call:
		return c.checkCall(n)
	case *model.Index:
		return c.checkIndex(n)
	default:
		return stype{kind: stUnknown}
	}
}

func (c *codeChecker) checkArray(n *model.ArrayLit) stype {
	// Homogeneous element type, inferred from the first non-none element.
	elem := stNone // `[ ]`, `[none]` stays polymorphic
	for _, el := range n.Elems {
		t := c.checkExpr(el)
		if t.kind == stNone {
			continue
		}
		if t.kind == stUnknown {
			continue // cannot prove anything about this element
		}
		if elem == stNone {
			elem = t.kind
			continue
		}
		if elem != t.kind {
			c.fail(el.PosOf(), "heterogeneous array: element is %s but array is %s", t.kind, elem)
			return stype{kind: stArray, elem: stUnknown}
		}
	}
	return stype{kind: stArray, elem: elem}
}

func (c *codeChecker) checkUnary(n *model.Unary) stype {
	t := c.checkExpr(n.X)
	switch n.Op {
	case "-":
		if num(t) || t.kind == stUnknown {
			return stype{kind: t.kind}
		}
		c.fail(n.Pos, "unary '-' requires a number, got %s", t.kind)
	case "not":
		// Truthiness accepts any type, so `not` is always well-typed.
		return stype{kind: stBool}
	}
	return stype{kind: stUnknown}
}

func (c *codeChecker) checkBinary(n *model.Binary) stype {
	lt := c.checkExpr(n.L)
	rt := c.checkExpr(n.R)
	switch n.Op {
	case "+":
		// Numbers stay in type; strings concatenate; array involvement builds an
		// array (see architecture.md, "Array operations").
		if num(lt) && num(rt) {
			if lt.kind != rt.kind {
				c.fail(n.Pos, "mixed arithmetic: cannot add %s and %s", lt.kind, rt.kind)
				return stype{kind: stUnknown}
			}
			return stype{kind: lt.kind}
		}
		if lt.kind == stString && rt.kind == stString {
			return stype{kind: stString}
		}
		if lt.kind == stArray || rt.kind == stArray {
			return c.checkedArrayConcat(n, lt, rt)
		}
		if lt.kind == stUnknown || rt.kind == stUnknown {
			return stype{kind: stUnknown}
		}
		c.fail(n.Pos, "cannot add %s and %s", lt.kind, rt.kind)
		return stype{kind: stUnknown}
	case "-", "*":
		if num(lt) && num(rt) {
			if lt.kind != rt.kind {
				c.fail(n.Pos, "mixed arithmetic: cannot use %q on %s and %s", n.Op, lt.kind, rt.kind)
				return stype{kind: stUnknown}
			}
			return stype{kind: lt.kind}
		}
		if lt.kind == stUnknown || rt.kind == stUnknown {
			return stype{kind: stUnknown}
		}
		c.fail(n.Pos, "cannot use %q on %s and %s", n.Op, lt.kind, rt.kind)
		return stype{kind: stUnknown}
	case "/":
		if lt.kind == stInt && rt.kind == stInt {
			return stype{kind: stInt} // integer division
		}
		if lt.kind == stFloat && rt.kind == stFloat {
			return stype{kind: stFloat}
		}
		if lt.kind != stUnknown && rt.kind != stUnknown && lt.kind != rt.kind {
			c.fail(n.Pos, "mixed arithmetic: cannot divide %s by %s", lt.kind, rt.kind)
		}
		return stype{kind: stUnknown}
	case "%":
		if lt.kind == stInt && rt.kind == stInt {
			return stype{kind: stInt}
		}
		if lt.kind != stUnknown && lt.kind != stInt {
			c.fail(n.Pos, "'%%' requires int operands, got %s", lt.kind)
			return stype{kind: stUnknown}
		}
		if rt.kind != stUnknown && rt.kind != stInt {
			c.fail(n.Pos, "'%%' requires int operands, got %s", rt.kind)
		}
		return stype{kind: stUnknown}
	case "==", "!=":
		c.checkEquality(n.Pos, lt, rt)
		return stype{kind: stBool}
	case "<", ">", "<=", ">=":
		c.checkOrdering(n.Pos, lt, rt)
		return stype{kind: stBool}
	case "and", "or":
		// Truthiness is not restricted statically; keep `x and y` permissive and
		// leave any type mismatch to runtime.
		return stype{kind: stBool}
	case "in":
		// `x in coll`: right side should be an array or dictionary; membership
		// yields a bool. Type checking of the collection is deferred to runtime.
		return stype{kind: stBool}
	case "not in":
		// `x not in y` is `not (x in y)` and has the same type behaviour.
		return stype{kind: stBool}
	default:
		return stype{kind: stUnknown}
	}
}

func (c *codeChecker) checkEquality(pos model.Pos, lt, rt stype) {
	if lt.kind == stUnknown || rt.kind == stUnknown {
		return
	}
	if lt.kind == stNone || rt.kind == stNone {
		return // none compares with anything
	}
	if lt.kind != rt.kind {
		c.fail(pos, "cannot compare %s and %s (use an explicit conversion)", lt.kind, rt.kind)
	}
}

func (c *codeChecker) checkOrdering(pos model.Pos, lt, rt stype) {
	// Ordering is defined on numbers of the same type and on strings.
	if num(lt) && num(rt) {
		if lt.kind != rt.kind {
			c.fail(pos, "mixed comparison: cannot order %s and %s", lt.kind, rt.kind)
		}
		return
	}
	if lt.kind == stUnknown || rt.kind == stUnknown {
		return
	}
	if lt.kind == stString && rt.kind == stString {
		return
	}
	c.fail(pos, "cannot order %s and %s", lt.kind, rt.kind)
}

// checkedArrayConcat analyses `a + b`/`a + scalar` where at least one side is a
// statically-known array, validating element-type compatibility.
func (c *codeChecker) checkedArrayConcat(n *model.Binary, lt, rt stype) stype {
	elem := stUnknown
	switch {
	case lt.kind == stArray && rt.kind == stArray:
		if lt.elem != stUnknown && lt.elem != stNone && rt.elem != stUnknown && rt.elem != stNone && lt.elem != rt.elem {
			c.fail(n.Pos, "heterogeneous array concat: %s[] + %s[]", lt.elem, rt.elem)
			return stype{kind: stArray, elem: stUnknown}
		}
		if lt.elem != stUnknown && lt.elem != stNone {
			elem = lt.elem
		}
		if elem == stUnknown || elem == stNone {
			elem = rt.elem
		}
		return stype{kind: stArray, elem: elem}
	case lt.kind == stArray && rt.kind != stUnknown && rt.kind != stNone:
		if lt.elem != stUnknown && lt.elem != stNone && lt.elem != rt.kind {
			c.fail(n.Pos, "cannot append %s to a %s[] array", rt.kind, lt.elem)
			return stype{kind: stArray, elem: stUnknown}
		}
		return stype{kind: stArray, elem: lt.elem}
	case rt.kind == stArray && lt.kind != stUnknown && lt.kind != stNone:
		if rt.elem != stUnknown && rt.elem != stNone && rt.elem != lt.kind {
			c.fail(n.Pos, "cannot prepend %s to a %s[] array", lt.kind, rt.elem)
			return stype{kind: stArray, elem: stUnknown}
		}
		return stype{kind: stArray, elem: rt.elem}
	default:
		return stype{kind: stArray, elem: stUnknown}
	}
}

func (c *codeChecker) checkTernary(n *model.Ternary) stype {
	c.checkExpr(n.Cond) // truthiness accepts any condition type
	a := c.checkExpr(n.A)
	b := c.checkExpr(n.B)
	// Both branches should agree; `none` is compatible with anything.
	if a.kind != stUnknown && b.kind != stUnknown && a.kind != stNone && b.kind != stNone && a.kind != b.kind {
		c.fail(n.Pos, "ternary branches disagree: %s vs %s", a.kind, b.kind)
		return stype{kind: stUnknown}
	}
	if a.kind != stUnknown {
		return a
	}
	return b
}

func (c *codeChecker) checkCall(n *model.Call) stype {
	// Only a handful of side effects / array mutations can be type-checked
	// statically. Everything else is left to runtime.
	if sel, ok := n.Fn.(*model.Select); ok {
		switch sel.Name {
		case "append", "insertAt":
			return c.checkArrayMutation(n, sel)
		case "removeAt":
			c.checkExpr(n.Fn)
			for _, a := range n.Args {
				c.checkExpr(a)
			}
			return stype{kind: stUnknown}
		}
	}
	// `set(obj, key, val)` is a builtin that mutates an object. In a lazy
	// template snippet, writing to a *global object* is a state mutation: reject
	// it statically when arg0 is provably an object name.
	if id, ok := n.Fn.(*model.Ident); ok && id.Name == "set" && c.lazy &&
		len(n.Args) >= 1 {
		if obj, ok := n.Args[0].(*model.Ident); ok && c.isObjectName(obj.Name) {
			c.fail(n.Pos, "cannot write to object %q via set() in a lazy template; only explicit `=>` functions may mutate", obj.Name)
			return stype{kind: stUnknown}
		}
	}
	// `clone` / `deep_clone` of a world object allocate a new object — a state
	// mutation, so it is rejected in a lazy template. Cloning a non-object value
	// is a plain value copy and stays allowed.
	if id, ok := n.Fn.(*model.Ident); ok && c.lazy &&
		(id.Name == "clone" || id.Name == "deep_clone") && len(n.Args) >= 1 {
		if obj, ok := n.Args[0].(*model.Ident); ok && c.isObjectName(obj.Name) {
			c.fail(n.Pos, "cannot clone %q in a lazy template; only explicit `=>` functions may create objects", obj.Name)
			return stype{kind: stUnknown}
		}
	}
	c.checkExpr(n.Fn)
	for _, a := range n.Args {
		c.checkExpr(a)
	}
	return stype{kind: stUnknown}
}

// checkArrayMutation validates `arr.append(x)` / `arr.insertAt(i, x)` when the
// receiver's element type and the argument's type are both statically known.
func (c *codeChecker) checkArrayMutation(n *model.Call, sel *model.Select) stype {
	recv := c.checkExpr(sel.X)
	c.checkExpr(n.Fn)
	if sel.Name == "insertAt" {
		// First argument is the index (int); the value is the last argument.
		if len(n.Args) >= 1 {
			c.checkExpr(n.Args[0])
		}
	}
	var val model.Expr
	if sel.Name == "append" {
		if len(n.Args) == 0 {
			return stype{kind: stUnknown}
		}
		val = n.Args[0]
	} else {
		if len(n.Args) < 2 {
			return stype{kind: stUnknown}
		}
		val = n.Args[len(n.Args)-1]
	}
	vt := c.checkExpr(val)
	if recv.kind == stArray && recv.elem != stUnknown && recv.elem != stNone &&
		vt.kind != stUnknown && vt.kind != stNone && vt.kind != recv.elem {
		c.fail(n.Pos, "cannot store a %s in a %s[] array", vt.kind, recv.elem)
		return stype{kind: stUnknown}
	}
	// A mutating call returns the array itself for chaining.
	return stype{kind: stArray, elem: stUnknown}
}

func (c *codeChecker) checkIndex(n *model.Index) stype {
	base := c.checkExpr(n.X)
	if n.IsSlice {
		if n.Lo != nil {
			c.checkExpr(n.Lo)
		}
		if n.Hi != nil {
			c.checkExpr(n.Hi)
		}
		if base.kind == stArray {
			return stype{kind: stArray, elem: base.elem}
		}
		return stype{kind: stUnknown}
	}
	if n.Index != nil {
		c.checkExpr(n.Index)
	}
	if base.kind == stArray {
		return stype{kind: base.elem}
	}
	return stype{kind: stUnknown}
}
