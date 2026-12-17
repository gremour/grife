package interpreter

import (
	"strings"

	"github.com/gremour/grife/model"
)

// evalExpr evaluates an expression to a *model.Value. Object names resolve to a
// KindRef value (targeting the object by ID); `.` resolves against rt.base.
func (rt *runtime) evalExpr(e model.Expr, env *env) (*model.Value, error) {
	switch n := e.(type) {
	case *model.IntLit:
		return model.NewInt(n.Val), nil
	case *model.FloatLit:
		return model.NewFloat(n.Val), nil
	case *model.StrLit:
		return model.NewString(n.Val), nil
	case *model.StrInterp:
		return rt.evalStrInterp(n, env)
	case *model.BoolLit:
		return model.NewBool(n.Val), nil
	case *model.NoneLit:
		return model.NewValueNone(), nil
	case *model.ObjectLit:
		return rt.evalObjectLit(n.Pos)
	case *model.ArrayLit:
		return rt.evalArray(n, env)
	case *model.Ident:
		return rt.evalIdent(n, env)
	case *model.FieldRef:
		return rt.evalFieldRef(n, env)
	case *model.DotSelf:
		return rt.evalDotSelf(n)
	case *model.Select:
		return rt.evalSelect(n, env)
	case *model.Unary:
		return rt.evalUnary(n, env)
	case *model.Binary:
		return rt.evalBinary(n, env)
	case *model.Ternary:
		return rt.evalTernary(n, env)
	case *model.Call:
		return rt.evalCall(n, env)
	case *model.Index:
		return rt.evalIndex(n, env)
	default:
		return nil, rt.errorf(e.PosOf(), "unknown expression %T", e)
	}
}

// evalStrInterp evaluates an interpolated code-layer string left to right:
// literal parts are copied verbatim and each `{ ... }` expression is evaluated
// in the current environment and spliced via its string form.
func (rt *runtime) evalStrInterp(n *model.StrInterp, env *env) (*model.Value, error) {
	var sb strings.Builder
	for _, part := range n.Parts {
		if part.Expr == nil {
			sb.WriteString(part.Text)
			continue
		}
		v, err := rt.evalExpr(part.Expr, env)
		if err != nil {
			return nil, err
		}
		s, err := rt.toString(v)
		if err != nil {
			return nil, err
		}
		sb.WriteString(s)
	}
	return model.NewString(sb.String()), nil
}

func (rt *runtime) evalArray(n *model.ArrayLit, env *env) (*model.Value, error) {
	elems := make([]*model.Value, len(n.Elems))
	elemKind := model.KindNone
	for i, el := range n.Elems {
		v, err := rt.evalExpr(el, env)
		if err != nil {
			return nil, err
		}
		elems[i] = v
		if elemKind == model.KindNone && v.Kind != model.KindNone {
			elemKind = v.Kind
		}
	}
	return model.NewArray(elems, elemKind), nil
}

// evalObjectLit implements the `object` keyword: it allocates a brand-new,
// empty world object in the state under a generated ID (`object1`, `object2`,
// ...) and returns a reference to it, so the caller can store it in a field of
// another object. Creating an object is a state mutation and is therefore
// disallowed from a lazy (read-only) snippet.
func (rt *runtime) evalObjectLit(pos model.Pos) (*model.Value, error) {
	if err := rt.guardWrite(pos); err != nil {
		return nil, err
	}
	o := model.NewObject(rt.st.NextObjectID("object"), nil)
	rt.st.Add(o)
	return model.NewRef(o.ID), nil
}

// evalIdent resolves a bare name: a code-local variable first, then a global
// object, a top-level function, a named constant, then a built-in name.
func (rt *runtime) evalIdent(n *model.Ident, env *env) (*model.Value, error) {
	if v, ok := env.lookup(n.Name); ok {
		return v, nil
	}
	if obj := rt.st.Get(n.Name); obj != nil {
		return model.NewRef(n.Name), nil
	}
	if fn, ok := rt.st.Functions()[n.Name]; ok {
		return fn, nil
	}
	if c, ok := rt.st.Constants()[n.Name]; ok {
		return c, nil
	}
	if IsBuiltin(n.Name) {
		// Leave built-ins to evalCall; a bare built-in name has no value.
	}
	return nil, rt.errorf(n.Pos, "undefined name %q", n.Name)
}

// evalFieldRef is `.name`: a field of the current object.
func (rt *runtime) evalFieldRef(n *model.FieldRef, env *env) (*model.Value, error) {
	if rt.base == nil {
		return nil, rt.errorf(n.Pos, "no base object to read field %q from", n.Name)
	}
	v, ok := rt.st.Lookup(rt.base, n.Name)
	if !ok {
		// A missing field on the current object reads as `none`.
		return model.NewValueNone(), nil
	}
	// A field whose value is a template (an interpolated string) is folded into
	// a finished string here, at read time, resolved against this object.
	return rt.resolveTemplate(v, rt.base)
}

// evalDotSelf is a bare `.`: a reference to the object in whose context this
// snippet runs. It is how a snippet refers to its own object as a value (e.g. a
// direction verb's `.do: => { go.do(.) }` passes itself to the go verb).
func (rt *runtime) evalDotSelf(n *model.DotSelf) (*model.Value, error) {
	if rt.base == nil {
		return nil, rt.errorf(n.Pos, "no base object for `.`")
	}
	return model.NewRef(rt.base.ID), nil
}

// evalSelect is `obj.field`: field access on a base expression.
func (rt *runtime) evalSelect(n *model.Select, env *env) (*model.Value, error) {
	recv, err := rt.evalExpr(n.X, env)
	if err != nil {
		return nil, err
	}
	return rt.readField(n.Pos, recv, n.Name)
}

func (rt *runtime) evalUnary(n *model.Unary, env *env) (*model.Value, error) {
	x, err := rt.evalExpr(n.X, env)
	if err != nil {
		return nil, err
	}
	switch n.Op {
	case "-":
		switch x.Kind {
		case model.KindInt:
			return model.NewInt(-x.Int), nil
		case model.KindFloat:
			return model.NewFloat(-x.Float), nil
		default:
			return nil, rt.errorf(n.Pos, "unary '-' requires a number, got %s", x.Kind)
		}
	case "not":
		return model.NewBool(!truthy(x)), nil
	default:
		return nil, rt.errorf(n.Pos, "unknown unary operator %q", n.Op)
	}
}

func (rt *runtime) evalTernary(n *model.Ternary, env *env) (*model.Value, error) {
	cond, err := rt.evalExpr(n.Cond, env)
	if err != nil {
		return nil, err
	}
	ok := truthy(cond)
	if ok {
		return rt.evalExpr(n.A, env)
	}
	return rt.evalExpr(n.B, env)
}
