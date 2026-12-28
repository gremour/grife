package interpreter

import (
	"sort"
	"strings"

	"github.com/gremour/grife/model"
)

// flowSignal carries a loop/return jump through nested statement lists.
type flowSignal uint8

const (
	sigNone flowSignal = iota
	sigBreak
	sigContinue
	sigReturn
)

// flowErr signals a `break`, `continue` or `return` that must jump to its
// handler. A `return` carries its value; break/continue carry none.
type flowErr struct {
	sig flowSignal
	val *model.Value
}

func (e *flowErr) Error() string { return "flow control" }

// evalStmts evaluates a statement list and returns its trailing value together
// with `bare` — whether that trailing value is an *unassigned* expression result
// (a candidate for the bare-value print sugar) rather than the product of an
// assignment. Loop and return signals are propagated as *flowErr so the
// innermost handler can act; the top-level caller translates them (see
// EvaluateArgs).
//
// An intermediate statement whose value is a string and is a bare value — an
// expression statement, a call that returns a string (e.g. `look.do()`), or an
// `if`/block branch whose final value is itself bare — is treated as a
// `print(...)` call: its text is appended to the printed output rather than
// silently discarded. A value produced by an *assignment* never prints, even
// when it surfaces through an `if` or a block (assignment consumes its own
// value). The final statement keeps its role as the implicit return value (so a
// final string is returned, not printed). Sugared statements that jump the flow
// (return/break/continue) are skipped.
func (rt *runtime) evalStmts(stmts []model.Stmt, env *env) (*model.Value, bool, error) {
	var last *model.Value
	bare := false
	for i, s := range stmts {
		v, isBare, err := rt.evalStmt(s, env)
		if err != nil {
			if fe, ok := err.(*flowErr); ok {
				if fe.sig == sigReturn {
					// Abort the whole function/snippet carrying the value.
					return fe.val, false, fe
				}
				return nil, false, err
			}
			return nil, false, err
		}
		// Implicit-print sugar: an intermediate statement that evaluates to an
		// *unassigned* string is printed rather than silently discarded. A value
		// produced by an assignment is never printed. (The final string is the
		// implicit return value instead.)
		if i < len(stmts)-1 && v != nil && v.Kind == model.KindString && isBare {
			rt.prt = append(rt.prt, v.Str)
			continue
		}
		if v != nil {
			last = v
			bare = isBare
		}
	}
	if last == nil {
		last = model.NewValueNone()
		bare = false
	}
	return last, bare, nil
}

// evalStmt evaluates one statement. It returns its value, `bare` (whether the
// value is an unassigned expression result, i.e. a candidate for the implicit
// print sugar), or a *flowErr when a break/continue/return must jump out.
func (rt *runtime) evalStmt(s model.Stmt, env *env) (*model.Value, bool, error) {
	switch n := s.(type) {
	case *model.ExprStmt:
		v, err := rt.evalExpr(n.X, env)
		return v, true, err

	case *model.BlockStmt:
		child := newEnv(env)
		return rt.evalStmts(n.Body, child)

	case *model.Assign:
		v, err := rt.evalAssign(n, env)
		return v, false, err

	case *model.If:
		return rt.evalIf(n, env)

	case *model.ForIn:
		v, err := rt.evalForIn(n, env)
		return v, false, err

	case *model.ForCond:
		v, err := rt.evalForCond(n, env)
		return v, false, err

	case *model.Break:
		return nil, false, &flowErr{sig: sigBreak}

	case *model.Continue:
		return nil, false, &flowErr{sig: sigContinue}

	case *model.Return:
		v := model.NewValueNone()
		if n.Value != nil {
			var err error
			v, err = rt.evalExpr(n.Value, env)
			if err != nil {
				return nil, false, err
			}
		}
		return v, false, &flowErr{sig: sigReturn, val: v}

	default:
		return nil, false, rt.errorf(model.Pos{}, "unknown statement %T", n)
	}
}

// truthy decides "what counts as true" uniformly in `if`, ternaries,
// condition loops and the boolean operators `and`/`or`/`not`. Only `none` and
// the boolean `false` are falsy; every other value (numbers, strings, arrays,
// dictionaries, references, functions, templates, `true`) is truthy. This is a
// deliberate, simple rule for optional fields: an undeclared `none` reads as
// false and anything that holds a value reads as true.
func truthy(v *model.Value) bool {
	switch v.Kind {
	case model.KindNone, model.KindBool:
		return v.Kind == model.KindBool && v.Bool
	default:
		return true
	}
}

func (rt *runtime) evalIf(n *model.If, env *env) (*model.Value, bool, error) {
	cond, err := rt.evalExpr(n.Cond, env)
	if err != nil {
		return nil, false, err
	}
	ok := truthy(cond)
	var body []model.Stmt
	if ok {
		body = n.Body
	} else {
		body = n.Else
	}
	if len(body) == 0 {
		return model.NewValueNone(), false, nil
	}
	child := newEnv(env)
	return rt.evalStmts(body, child)
}

// runBody evaluates a loop body, returning a *flowErr if a break, continue or
// return fired. The caller (loop) decides how to react.
func (rt *runtime) runBody(body []model.Stmt, env *env) (*flowErr, error) {
	_, _, err := rt.evalStmts(body, env)
	if err != nil {
		if fe, ok := err.(*flowErr); ok {
			return fe, nil
		}
		return nil, err
	}
	return nil, nil
}

func (rt *runtime) evalForIn(n *model.ForIn, env *env) (*model.Value, error) {
	seq, err := rt.evalExpr(n.Seq, env)
	if err != nil {
		return nil, err
	}
	outer := newEnv(env)
	swap := func(fe *flowErr) (*model.Value, error) {
		switch fe.sig {
		case sigBreak:
			return model.NewValueNone(), nil
		case sigReturn:
			return fe.val, fe
		default: // continue is handled by the iteration below
			return nil, nil
		}
	}
	switch seq.Kind {
	case model.KindArray:
		items := make([]*model.Value, len(seq.Array))
		copy(items, seq.Array)
		for _, el := range items {
			iter := newEnv(outer)
			iter.def(n.Var, el)
			fe, err := rt.runBody(n.Body, iter)
			if err != nil {
				return nil, err
			}
			if fe == nil || fe.sig == sigContinue {
				continue
			}
			return swap(fe)
		}
	case model.KindDict:
		keys := sortedKeys(seq.Dict)
		for _, k := range keys {
			iter := newEnv(outer)
			iter.def(n.Var, model.NewString(k))
			fe, err := rt.runBody(n.Body, iter)
			if err != nil {
				return nil, err
			}
			if fe == nil || fe.sig == sigContinue {
				continue
			}
			return swap(fe)
		}
	case model.KindRef:
		obj := rt.st.Get(seq.Ref)
		if obj == nil {
			return nil, rt.errorf(n.Pos, "unknown object %q", seq.Ref)
		}
		keys := sortedKeys(obj.Fields)
		for _, k := range keys {
			iter := newEnv(outer)
			iter.def(n.Var, model.NewString(k))
			fe, err := rt.runBody(n.Body, iter)
			if err != nil {
				return nil, err
			}
			if fe == nil || fe.sig == sigContinue {
				continue
			}
			return swap(fe)
		}
	case model.KindInt:
		for i := int64(0); i < seq.Int; i++ {
			iter := newEnv(outer)
			iter.def(n.Var, model.NewInt(i))
			fe, err := rt.runBody(n.Body, iter)
			if err != nil {
				return nil, err
			}
			if fe == nil || fe.sig == sigContinue {
				continue
			}
			return swap(fe)
		}
	case model.KindNone:
		// `for x in none` is an empty loop: an undeclared optional collection
		// iterates zero times instead of being an error.
	default:
		return nil, rt.errorf(n.Pos, "cannot iterate over %s", seq.Kind)
	}
	return model.NewValueNone(), nil
}

func (rt *runtime) evalForCond(n *model.ForCond, env *env) (*model.Value, error) {
	for {
		cond, err := rt.evalExpr(n.Cond, env)
		if err != nil {
			return nil, err
		}
		ok := truthy(cond)
		if !ok {
			return model.NewValueNone(), nil
		}
		child := newEnv(env)
		fe, err := rt.runBody(n.Body, child)
		if err != nil {
			return nil, err
		}
		if fe != nil {
			switch fe.sig {
			case sigBreak:
				return model.NewValueNone(), nil
			case sigReturn:
				return fe.val, fe
			case sigContinue:
				// continue: fall through to re-check the condition
			}
		}
	}
}

func (rt *runtime) evalAssign(n *model.Assign, env *env) (*model.Value, error) {
	// `++` / `--`: require an int lvalue, mutate it by ±1, return no value.
	if n.Op == "++" || n.Op == "--" {
		return rt.evalIncDec(n, env)
	}
	// Compound assignment: combine the lvalue with the RHS in place.
	if n.Op == "+=" || n.Op == "-=" || n.Op == "*=" || n.Op == "/=" {
		return rt.evalCompound(n, env)
	}
	// Plain `=`: declare-or-assign.
	val, err := rt.evalExpr(n.Value, env)
	if err != nil {
		return nil, err
	}
	switch t := n.Target.(type) {
	case *model.Ident:
		if rt.mutateLocal(env, t.Name, val) {
			return val, nil
		}
		// Not an existing local: this would declare a new one. Forbid rebinding
		// a global object/function — only its fields may be assigned. (The
		// static check catches statically-known globals; this guard also covers
		// the dynamic case.)
		if rt.st.Get(t.Name) != nil || rt.st.Functions()[t.Name] != nil {
			return nil, rt.errorf(n.Pos, "cannot assign a value to the global %q; only its fields can be assigned", t.Name)
		}
		env.def(t.Name, val)
	default:
		if err := rt.writeLValue(n.Target, env, val); err != nil {
			return nil, err
		}
	}
	return val, nil
}

// evalIncDec implements `++` and `--` on an int lvalue. The operators mutate the
// lvalue in place and, like Go, produce no value (they are statements, not
// expressions).
func (rt *runtime) evalIncDec(n *model.Assign, env *env) (*model.Value, error) {
	cur, err := rt.readLValue(n.Target, env)
	if err != nil {
		return nil, err
	}
	if cur.Kind != model.KindInt {
		return nil, rt.errorf(n.Pos, "'%s' requires an int field, got %s", n.Op, cur.Kind)
	}
	delta := int64(1)
	if n.Op == "--" {
		delta = -1
	}
	if err := rt.writeLValue(n.Target, env, model.NewInt(cur.Int+delta)); err != nil {
		return nil, err
	}
	return model.NewValueNone(), nil
}

// evalCompound implements the compound assignments `+=` / `-=` / `*=` / `/=`.
// It reads the lvalue, applies the operator to it and the RHS, writes the result
// back and returns that result.
func (rt *runtime) evalCompound(n *model.Assign, env *env) (*model.Value, error) {
	cur, err := rt.readLValue(n.Target, env)
	if err != nil {
		return nil, err
	}
	r, err := rt.evalExpr(n.Value, env)
	if err != nil {
		return nil, err
	}
	var res *model.Value
	switch n.Op {
	case "+=":
		res, err = rt.binaryAdd(&model.Binary{Pos: n.Pos, Op: "+", L: n.Target, R: n.Value}, cur, r)
	case "-=", "*=":
		// binaryArith picks `-` or `*` from the Op; hand it the trimmed operator.
		bop := strings.TrimSuffix(n.Op, "=")
		res, err = rt.binaryArith(&model.Binary{Pos: n.Pos, Op: bop, L: n.Target, R: n.Value}, cur, r)
	case "/=":
		res, err = rt.binaryDiv(n.Pos, cur, r)
	}
	if err != nil {
		return nil, err
	}
	if err := rt.writeLValue(n.Target, env, res); err != nil {
		return nil, err
	}
	return res, nil
}

// readLValue evaluates an lvalue target to its current value.
func (rt *runtime) readLValue(t model.Expr, env *env) (*model.Value, error) {
	switch x := t.(type) {
	case *model.Ident:
		if v, ok := env.lookup(x.Name); ok {
			return v, nil
		}
		return nil, rt.errorf(x.Pos, "cannot read undeclared local %q", x.Name)
	case *model.FieldRef:
		if rt.base == nil {
			return nil, rt.errorf(x.Pos, "no base object to read field %q from", x.Name)
		}
		v, ok := rt.st.Lookup(rt.base, x.Name)
		if !ok {
			// A missing field on the current object reads as `none`.
			return model.NewValueNone(), nil
		}
		return rt.resolveTemplate(v, rt.base)
	case *model.Select:
		recv, err := rt.evalExpr(x.X, env)
		if err != nil {
			return nil, err
		}
		return rt.readField(x.Pos, recv, x.Name)
	case *model.Index:
		if x.IsSlice {
			return nil, rt.errorf(x.Pos, "cannot read a slice")
		}
		base, err := rt.evalExpr(x.X, env)
		if err != nil {
			return nil, err
		}
		if base.Kind == model.KindString {
			return nil, rt.errorf(x.Pos, "cannot update an immutable string index")
		}
		idx, err := rt.evalExpr(x.Index, env)
		if err != nil {
			return nil, err
		}
		v, err := rt.indexGet(base, idx)
		if err != nil {
			return nil, rt.errorf(x.Pos, "%s", err.Error())
		}
		return v, nil
	default:
		return nil, rt.errorf(x.PosOf(), "cannot read %T as an lvalue", t)
	}
}

// writeLValue writes val to an lvalue target. It mirrors the non-declare write
// logic of the plain `=` path.
func (rt *runtime) writeLValue(t model.Expr, env *env, val *model.Value) error {
	switch x := t.(type) {
	case *model.Ident:
		if !rt.mutateLocal(env, x.Name, val) {
			return rt.errorf(x.Pos, "cannot assign to undeclared local %q", x.Name)
		}
		return nil
	case *model.FieldRef:
		if rt.base == nil {
			return rt.errorf(x.Pos, "no base object to write field %q to", x.Name)
		}
		if err := rt.guardWrite(x.Pos); err != nil {
			return err
		}
		rt.base.Fields[x.Name] = val
		return nil
	case *model.Select:
		recv, err := rt.evalExpr(x.X, env)
		if err != nil {
			return err
		}
		if err := rt.writeField(x.Pos, recv, x.Name, val); err != nil {
			return rt.errorf(x.Pos, "%s", err.Error())
		}
		return nil
	case *model.Index:
		if x.IsSlice {
			return rt.errorf(x.Pos, "cannot assign to a slice")
		}
		base, err := rt.evalExpr(x.X, env)
		if err != nil {
			return err
		}
		idx, err := rt.evalExpr(x.Index, env)
		if err != nil {
			return err
		}
		if err := rt.indexSet(base, idx, val); err != nil {
			return rt.errorf(x.Pos, "%s", err.Error())
		}
		return nil
	default:
		return rt.errorf(t.PosOf(), "cannot assign to %T", t)
	}
}

// mutateLocal updates an existing local binding wherever it was declared
// (Go-style `=` on an outer-scope local). It returns false when the name is not
// a local at all.
func (rt *runtime) mutateLocal(env *env, name string, val *model.Value) bool {
	for s := env; s != nil; s = s.parent {
		if _, ok := s.vars[name]; ok {
			s.vars[name] = val
			return true
		}
	}
	return false
}

// guardWrite rejects object mutation from a lazy (read-only) context. This is a
// defensive backstop — the static code check already rejects it at parse time.
func (rt *runtime) guardWrite(pos model.Pos) error {
	if rt.lazy {
		return rt.errorf(pos, "cannot mutate the state from a lazy snippet")
	}
	return nil
}

func (rt *runtime) readField(pos model.Pos, recv *model.Value, name string) (*model.Value, error) {
	switch recv.Kind {
	case model.KindRef:
		obj := rt.st.Get(recv.Ref)
		if obj == nil {
			return nil, rt.errorf(pos, "unknown object %s", strq(recv.Ref))
		}
		v, ok := rt.st.Lookup(obj, name)
		if !ok {
			// A missing field on an object reads as `none` (architecture §3).
			return model.NewValueNone(), nil
		}
		return rt.resolveTemplate(v, obj)
	case model.KindDict:
		v, ok := recv.Dict[name]
		if !ok {
			// A missing dictionary key reads as `none`.
			return model.NewValueNone(), nil
		}
		return rt.resolveTemplate(v, nil)
	case model.KindNone:
		// Reading a field of `none` is `none` (architecture §3).
		return model.NewValueNone(), nil
	default:
		return nil, rt.errorf(pos, "cannot read field of a %s", recv.Kind)
	}
}

func (rt *runtime) writeField(pos model.Pos, recv *model.Value, name string, val *model.Value) error {
	switch recv.Kind {
	case model.KindRef:
		// Writing a field of a world object is a state mutation; disallowed from
		// a lazy snippet. Local dict/array value writes are not guarded.
		if err := rt.guardWrite(pos); err != nil {
			return err
		}
		obj := rt.st.Get(recv.Ref)
		if obj == nil {
			return rt.errorf(pos, "unknown object %s", strq(recv.Ref))
		}
		obj.Fields[name] = val
		return nil
	case model.KindDict:
		recv.Dict[name] = val
		return nil
	default:
		return rt.errorf(pos, "cannot write field of a %s", recv.Kind)
	}
}

func sortedKeys(m map[string]*model.Value) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
