package interpreter

import (
	"sort"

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

// evalStmts evaluates a statement list and returns its trailing value. Loop and
// return signals are propagated as *flowErr so the innermost handler can act;
// the top-level caller translates them (see EvaluateArgs).
func (rt *runtime) evalStmts(stmts []model.Stmt, env *env) (*model.Value, error) {
	var last *model.Value
	for _, s := range stmts {
		v, err := rt.evalStmt(s, env)
		if err != nil {
			if fe, ok := err.(*flowErr); ok {
				if fe.sig == sigReturn {
					// Abort the whole function/snippet carrying the value.
					return fe.val, fe
				}
				return nil, err
			}
			return nil, err
		}
		if v != nil {
			last = v
		}
	}
	if last == nil {
		last = model.NewValueNone()
	}
	return last, nil
}

// evalStmt evaluates one statement. It returns its value (or nil), or a
// *flowErr when a break/continue/return must jump out.
func (rt *runtime) evalStmt(s model.Stmt, env *env) (*model.Value, error) {
	switch n := s.(type) {
	case *model.ExprStmt:
		return rt.evalExpr(n.X, env)

	case *model.BlockStmt:
		child := newEnv(env)
		return rt.evalStmts(n.Body, child)

	case *model.Assign:
		return rt.evalAssign(n, env)

	case *model.If:
		return rt.evalIf(n, env)

	case *model.ForIn:
		return rt.evalForIn(n, env)

	case *model.ForCond:
		return rt.evalForCond(n, env)

	case *model.Break:
		return nil, &flowErr{sig: sigBreak}

	case *model.Continue:
		return nil, &flowErr{sig: sigContinue}

	case *model.Return:
		v := model.NewValueNone()
		if n.Value != nil {
			var err error
			v, err = rt.evalExpr(n.Value, env)
			if err != nil {
				return nil, err
			}
		}
		return v, &flowErr{sig: sigReturn, val: v}

	default:
		return nil, rt.errorf(model.Pos{}, "unknown statement %T", n)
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

func (rt *runtime) evalIf(n *model.If, env *env) (*model.Value, error) {
	cond, err := rt.evalExpr(n.Cond, env)
	if err != nil {
		return nil, err
	}
	ok := truthy(cond)
	var body []model.Stmt
	if ok {
		body = n.Body
	} else {
		body = n.Else
	}
	if len(body) == 0 {
		return model.NewValueNone(), nil
	}
	child := newEnv(env)
	return rt.evalStmts(body, child)
}

// runBody evaluates a loop body, returning a *flowErr if a break, continue or
// return fired. The caller (loop) decides how to react.
func (rt *runtime) runBody(body []model.Stmt, env *env) (*flowErr, error) {
	_, err := rt.evalStmts(body, env)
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
	val, err := rt.evalExpr(n.Value, env)
	if err != nil {
		return nil, err
	}
	switch t := n.Target.(type) {
	case *model.Ident:
		if n.Declare {
			env.def(t.Name, val)
		} else if !rt.mutateLocal(env, t.Name, val) {
			return nil, rt.errorf(n.Pos, "cannot assign to undeclared local %q", t.Name)
		}
	case *model.FieldRef:
		if rt.base == nil {
			return nil, rt.errorf(n.Pos, "no base object to write field %q to", t.Name)
		}
		if err := rt.guardWrite(n.Pos); err != nil {
			return nil, err
		}
		rt.base.Fields[t.Name] = val
	case *model.Select:
		recv, err := rt.evalExpr(t.X, env)
		if err != nil {
			return nil, err
		}
		if err := rt.writeField(recv, t.Name, val); err != nil {
			return nil, rt.errorf(n.Pos, "%s", err.Error())
		}
	case *model.Index:
		// `obj["k"] = v` / `arr[i] = v`: resolve the base and index, then write.
		if t.IsSlice {
			return nil, rt.errorf(n.Pos, "cannot assign to a slice")
		}
		base, err := rt.evalExpr(t.X, env)
		if err != nil {
			return nil, err
		}
		idx, err := rt.evalExpr(t.Index, env)
		if err != nil {
			return nil, err
		}
		if err := rt.indexSet(base, idx, val); err != nil {
			return nil, rt.errorf(n.Pos, "%s", err.Error())
		}
	default:
		return nil, rt.errorf(t.PosOf(), "cannot assign to %T", n.Target)
	}
	return val, nil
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

func (rt *runtime) readField(recv *model.Value, name string) (*model.Value, error) {
	switch recv.Kind {
	case model.KindRef:
		obj := rt.st.Get(recv.Ref)
		if obj == nil {
			return nil, &rtError{msg: "unknown object " + strq(recv.Ref)}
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
	default:
		return nil, &rtError{msg: "cannot read field of a " + recv.Kind.String()}
	}
}

func (rt *runtime) writeField(recv *model.Value, name string, val *model.Value) error {
	switch recv.Kind {
	case model.KindRef:
		// Writing a field of a world object is a state mutation; disallowed from
		// a lazy snippet. Local dict/array value writes are not guarded.
		if err := rt.guardWrite(model.Pos{}); err != nil {
			return &rtError{msg: err.Error()}
		}
		obj := rt.st.Get(recv.Ref)
		if obj == nil {
			return &rtError{msg: "unknown object " + strq(recv.Ref)}
		}
		obj.Fields[name] = val
		return nil
	case model.KindDict:
		recv.Dict[name] = val
		return nil
	default:
		return &rtError{msg: "cannot write field of a " + recv.Kind.String()}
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
