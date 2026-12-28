package interpreter

import (
	"strings"

	"github.com/gremour/grife/model"
)

func (rt *runtime) evalBinary(n *model.Binary, env *env) (*model.Value, error) {
	l, err := rt.evalExpr(n.L, env)
	if err != nil {
		return nil, err
	}
	switch n.Op {
	case "and", "or":
		// Short-circuiting boolean operators over truthiness (none/false are
		// falsy, everything else is truthy). `and` needs the left true before it
		// evaluates the right; `or` short-circuits on a true left.
		left := truthy(l)
		if n.Op == "and" {
			if !left {
				return model.NewBool(false), nil
			}
		} else if left {
			return model.NewBool(true), nil
		}
		r, err := rt.evalExpr(n.R, env)
		if err != nil {
			return nil, err
		}
		return model.NewBool(truthy(r)), nil
	}

	r, err := rt.evalExpr(n.R, env)
	if err != nil {
		return nil, err
	}

	switch n.Op {
	case "+":
		return rt.binaryAdd(n, l, r)
	case "-", "*":
		return rt.binaryArith(n, l, r)
	case "/":
		return rt.binaryDiv(n.Pos, l, r)
	case "%":
		if l.Kind != model.KindInt || r.Kind != model.KindInt {
			return nil, rt.errorf(n.Pos, "'%%' requires int operands, got %s and %s", l.Kind, r.Kind)
		}
		if r.Int == 0 {
			return nil, rt.errorf(n.Pos, "division by zero")
		}
		return model.NewInt(l.Int % r.Int), nil
	case "==", "!=":
		eq, err := rt.rawEqual(l, r)
		if err != nil {
			return nil, err
		}
		if n.Op == "!=" {
			return model.NewBool(!eq), nil
		}
		return model.NewBool(eq), nil
	case "<", ">", "<=", ">=":
		cmp, err := rt.compare(n, l, r)
		if err != nil {
			return nil, err
		}
		return model.NewBool(cmp), nil
	case "in":
		return rt.binaryIn(n.Pos, l, r)
	case "not in":
		v, err := rt.binaryIn(n.Pos, l, r)
		if err != nil {
			return nil, err
		}
		return model.NewBool(!v.Bool), nil
	default:
		return nil, rt.errorf(n.Pos, "unknown operator %q", n.Op)
	}
}

// binaryIn implements the `x in coll` operator: membership in an array
// (reference equality via rawEqual) or a key in a dictionary (string key). The
// right operand may be `none` (an undeclared collection), which yields false.
func (rt *runtime) binaryIn(pos model.Pos, l, r *model.Value) (*model.Value, error) {
	switch r.Kind {
	case model.KindArray:
		for _, el := range r.Array {
			eq, err := rt.rawEqual(l, el)
			if err != nil {
				continue
			}
			if eq {
				return model.NewBool(true), nil
			}
		}
		return model.NewBool(false), nil
	case model.KindDict:
		if l.Kind != model.KindString {
			return nil, rt.errorf(pos, "'in' on a dictionary needs a string key, got %s", l.Kind)
		}
		_, ok := r.Dict[l.Str]
		return model.NewBool(ok), nil
	case model.KindRef:
		// `"field" in obj` reports whether the object carries the field (own or
		// inherited). The left side must be a string field name. Any other left
		// operand falls through to the single-value handling below: a lone object
		// reference on the right is a one-element collection, so `x in obj` is
		// membership of x in `[obj]` (matching `x in [obj]`).
		if l.Kind == model.KindString {
			obj := rt.st.Get(r.Ref)
			if obj == nil {
				return model.NewBool(false), nil
			}
			_, ok := rt.st.Lookup(obj, l.Str)
			return model.NewBool(ok), nil
		}
	case model.KindNone:
		return model.NewBool(false), nil
	}
	// A single non-array value on the right is treated as a one-element array
	// (architecture-stdlib.md §5's uniform collection convention): `x in val`
	// means the same as `x in [val]`. This lets `.inv` declared as a lone `@ref`
	// be tested for membership without wrapping it in square brackets.
	eq, err := rt.rawEqual(l, r)
	if err != nil {
		return model.NewBool(false), nil
	}
	return model.NewBool(eq), nil
}

func (rt *runtime) binaryAdd(n *model.Binary, l, r *model.Value) (*model.Value, error) {
	// Array involvement builds a new array (never mutates).
	if l.Kind == model.KindArray || r.Kind == model.KindArray {
		return rt.arrayConcat(l, r)
	}
	if l.Kind == model.KindString && r.Kind == model.KindString {
		return model.NewString(l.Str + r.Str), nil
	}
	if l.Kind == model.KindInt && r.Kind == model.KindInt {
		return model.NewInt(l.Int + r.Int), nil
	}
	if l.Kind == model.KindFloat && r.Kind == model.KindFloat {
		return model.NewFloat(l.Float + r.Float), nil
	}
	if l.Kind == r.Kind {
		return nil, rt.errorf(n.Pos, "cannot add %s values", l.Kind)
	}
	return nil, rt.errorf(n.Pos, "mixed arithmetic: cannot add %s and %s", l.Kind, r.Kind)
}

func (rt *runtime) binaryArith(n *model.Binary, l, r *model.Value) (*model.Value, error) {
	if l.Kind != r.Kind {
		return nil, rt.errorf(n.Pos, "mixed arithmetic: cannot use %q on %s and %s", n.Op, l.Kind, r.Kind)
	}
	switch l.Kind {
	case model.KindInt:
		if n.Op == "-" {
			return model.NewInt(l.Int - r.Int), nil
		}
		return model.NewInt(l.Int * r.Int), nil
	case model.KindFloat:
		if n.Op == "-" {
			return model.NewFloat(l.Float - r.Float), nil
		}
		return model.NewFloat(l.Float * r.Float), nil
	default:
		return nil, rt.errorf(n.Pos, "cannot use %q on %s values", n.Op, l.Kind)
	}
}

// binaryDiv implements `/` for two same-typed numbers (int division truncates
// toward zero, like Go).
func (rt *runtime) binaryDiv(pos model.Pos, l, r *model.Value) (*model.Value, error) {
	if lt, rt2 := l.Kind, r.Kind; lt == rt2 {
		switch lt {
		case model.KindInt:
			if r.Int == 0 {
				return nil, rt.errorf(pos, "division by zero")
			}
			return model.NewInt(l.Int / r.Int), nil
		case model.KindFloat:
			if r.Float == 0 {
				return nil, rt.errorf(pos, "division by zero")
			}
			return model.NewFloat(l.Float / r.Float), nil
		}
	}
	if l.Kind != r.Kind {
		return nil, rt.errorf(pos, "mixed arithmetic: cannot divide %s by %s", l.Kind, r.Kind)
	}
	return nil, rt.errorf(pos, "division requires numbers, got %s", l.Kind)
}

// arrayConcat builds a NEW array from l and r (at least one is an array).
// Element-type checks are enforced: appending a non-matching type is an error.
func (rt *runtime) arrayConcat(l, r *model.Value) (*model.Value, error) {
	var a, b *model.Value
	if l.Kind == model.KindArray {
		a, b = l, r
	} else {
		a, b = r, l // l is scalar, a is the array
	}
	// When b is an array, concatenate; when it is a scalar, append it.
	var elems []*model.Value
	elemKind := a.ElemKind
	bIsArray := b.Kind == model.KindArray
	appendElem := func(v *model.Value) error {
		if elemKind == model.KindNone && v.Kind != model.KindNone {
			elemKind = v.Kind
		}
		if elemKind != model.KindNone && v.Kind != model.KindNone && v.Kind != elemKind {
			return &rtError{msg: "heterogeneous array: cannot store a " + v.Kind.String() + " in a " + elemKind.String() + "[]"}
		}
		elems = append(elems, v)
		return nil
	}
	for _, v := range a.Array {
		if err := appendElem(v); err != nil {
			return nil, err
		}
	}
	if bIsArray {
		for _, v := range b.Array {
			if err := appendElem(v); err != nil {
				return nil, err
			}
		}
	} else {
		if err := appendElem(b); err != nil {
			return nil, err
		}
	}
	return model.NewArray(elems, elemKind), nil
}

// rawEqual implements `==`/`!=`: reference equality for arrays, objects and
// dictionaries; structural equality would need deep_equals. Scalars compare by
// value; a comparison of different types is an error.
func (rt *runtime) rawEqual(a, b *model.Value) (bool, error) {
	if a.Kind == model.KindNone || b.Kind == model.KindNone {
		return a.Kind == model.KindNone && b.Kind == model.KindNone, nil
	}
	if a.Kind == model.KindArray || b.Kind == model.KindArray {
		return a == b, nil // reference equality
	}
	if a.Kind == model.KindDict || b.Kind == model.KindDict {
		return a == b, nil
	}
	if a.Kind == model.KindRef && b.Kind == model.KindRef {
		return a.Ref == b.Ref, nil
	}
	if a.Kind != b.Kind {
		return false, &rtError{msg: "cannot compare " + a.Kind.String() + " and " + b.Kind.String()}
	}
	switch a.Kind {
	case model.KindInt:
		return a.Int == b.Int, nil
	case model.KindFloat:
		return a.Float == b.Float, nil
	case model.KindBool:
		return a.Bool == b.Bool, nil
	case model.KindString:
		return a.Str == b.Str, nil
	}
	return a == b, nil
}

func (rt *runtime) compare(n *model.Binary, l, r *model.Value) (bool, error) {
	// Ordering is defined on numbers of the same type and on strings.
	if l.Kind == model.KindString && r.Kind == model.KindString {
		c := strings.Compare(l.Str, r.Str)
		return orderResult(n.Op, c), nil
	}
	if (l.Kind == model.KindInt || l.Kind == model.KindFloat) &&
		(r.Kind == model.KindInt || r.Kind == model.KindFloat) {
		if l.Kind != r.Kind {
			return false, &rtError{msg: "mixed comparison: cannot order " + l.Kind.String() + " and " + r.Kind.String()}
		}
		var c int
		if l.Kind == model.KindInt {
			switch {
			case l.Int < r.Int:
				c = -1
			case l.Int > r.Int:
				c = 1
			}
		} else {
			switch {
			case l.Float < r.Float:
				c = -1
			case l.Float > r.Float:
				c = 1
			}
		}
		return orderResult(n.Op, c), nil
	}
	return false, &rtError{msg: "cannot order " + l.Kind.String() + " and " + r.Kind.String()}
}

func orderResult(op string, c int) bool {
	switch op {
	case "<":
		return c < 0
	case "<=":
		return c <= 0
	case ">":
		return c > 0
	case ">=":
		return c >= 0
	}
	return false
}

// evalIndex implements `a[i]` (array/string) and `obj["k"]` (dict/object).
func (rt *runtime) evalIndex(n *model.Index, env *env) (*model.Value, error) {
	base, err := rt.evalExpr(n.X, env)
	if err != nil {
		return nil, err
	}
	if n.IsSlice {
		lo, hi := 0, -1
		if n.Lo != nil {
			v, err := rt.evalExpr(n.Lo, env)
			if err != nil {
				return nil, err
			}
			if v.Kind != model.KindInt {
				return nil, rt.errorf(n.Pos, "slice bound must be int, got %s", v.Kind)
			}
			lo = int(v.Int)
		}
		if n.Hi != nil {
			v, err := rt.evalExpr(n.Hi, env)
			if err != nil {
				return nil, err
			}
			if v.Kind != model.KindInt {
				return nil, rt.errorf(n.Pos, "slice bound must be int, got %s", v.Kind)
			}
			hi = int(v.Int)
		}
		return rt.slice(base, lo, hi)
	}
	// Single index: `obj["k"]` or `arr[i]`.
	if base.Kind == model.KindString {
		if n.Index == nil {
			return nil, rt.errorf(n.Pos, "index required")
		}
		i, err := rt.indexInt(n, env)
		if err != nil {
			return nil, err
		}
		return rt.stringAt(base, i)
	}
	idx, err := rt.evalExpr(n.Index, env)
	if err != nil {
		return nil, err
	}
	v, err := rt.indexGet(base, idx)
	if err != nil {
		// Attach the index expression's position so the runtime error renders
		// Rust-style (source line + caret), not as a bare message. Mirrors the
		// write path in writeLValue.
		return nil, rt.errorf(n.Pos, "%s", err.Error())
	}
	return v, nil
}

func (rt *runtime) indexInt(n *model.Index, env *env) (int, error) {
	v, err := rt.evalExpr(n.Index, env)
	if err != nil {
		return 0, err
	}
	if v.Kind != model.KindInt {
		return 0, rt.errorf(n.Pos, "index must be int, got %s", v.Kind)
	}
	return int(v.Int), nil
}

func (rt *runtime) indexGet(base, idx *model.Value) (*model.Value, error) {
	switch base.Kind {
	case model.KindArray:
		if idx.Kind != model.KindInt {
			return nil, &rtError{msg: "array index must be int, got " + idx.Kind.String()}
		}
		i := int(idx.Int)
		if i < 0 || i >= len(base.Array) {
			return nil, &rtError{msg: "index out of range"}
		}
		return base.Array[i], nil
	case model.KindString:
		if idx.Kind != model.KindInt {
			return nil, &rtError{msg: "string index must be int"}
		}
		i := int(idx.Int)
		return rt.stringAt(base, i)
	case model.KindDict:
		if idx.Kind != model.KindString {
			return nil, &rtError{msg: "dictionary key must be a string"}
		}
		v, ok := base.Dict[idx.Str]
		if !ok {
			// A missing dictionary key reads as `none`.
			return model.NewValueNone(), nil
		}
		return rt.resolveTemplate(v, nil)
	case model.KindRef:
		if idx.Kind != model.KindString {
			return nil, &rtError{msg: "object lookup key must be a string, have '" + idx.Kind.String() + "'"}
		}
		obj := rt.st.Get(base.Ref)
		if obj == nil {
			return nil, &rtError{msg: "unknown object " + strq(base.Ref)}
		}
		v, ok := rt.st.Lookup(obj, idx.Str)
		if !ok {
			// A missing field on an object reads as `none`.
			return model.NewValueNone(), nil
		}
		return rt.resolveTemplate(v, obj)
	default:
		return nil, &rtError{msg: "cannot index a " + base.Kind.String()}
	}
}

// indexSet writes to an indexed target (`obj["k"] = v` / `arr[i] = v`).
// Array element mutation is a value-level change (like `append`), allowed even
// in a lazy snippet; dict/object writes mutate the game world and are guarded
// from a lazy context. String indexing is read-only (strings are immutable in
// Grife).
func (rt *runtime) indexSet(base, idx, val *model.Value) error {
	switch base.Kind {
	case model.KindArray:
		if idx.Kind != model.KindInt {
			return &rtError{msg: "array index must be int, got " + idx.Kind.String()}
		}
		i := int(idx.Int)
		if i < 0 || i >= len(base.Array) {
			return &rtError{msg: "index out of range"}
		}
		if err := rt.checkElemType(base, val); err != nil {
			return err
		}
		base.Array[i] = val
		return nil
	case model.KindDict:
		if idx.Kind != model.KindString {
			return &rtError{msg: "dictionary key must be a string"}
		}
		base.Dict[idx.Str] = val
		return nil
	case model.KindRef:
		// Writing to a world object's field is a state mutation; disallowed from
		// a lazy snippet.
		if err := rt.guardWrite(model.Pos{}); err != nil {
			return &rtError{msg: err.Error()}
		}
		if idx.Kind != model.KindString {
			return &rtError{msg: "object lookup key must be a string, have '" + idx.Kind.String() + "'"}
		}
		obj := rt.st.Get(base.Ref)
		if obj == nil {
			return &rtError{msg: "unknown object " + strq(base.Ref)}
		}
		obj.Fields[idx.Str] = val
		return nil
	case model.KindString:
		return &rtError{msg: "cannot write to an immutable string"}
	default:
		return &rtError{msg: "cannot assign an index of a " + base.Kind.String()}
	}
}

func (rt *runtime) slice(base *model.Value, lo, hi int) (*model.Value, error) {
	if base.Kind != model.KindArray {
		return nil, &rtError{msg: "cannot slice a " + base.Kind.String()}
	}
	n := len(base.Array)
	if lo < 0 {
		lo = 0
	}
	if hi < 0 || hi > n {
		hi = n
	}
	if lo > hi {
		lo = hi
	}
	elems := make([]*model.Value, hi-lo)
	copy(elems, base.Array[lo:hi])
	return model.NewArray(elems, base.ElemKind), nil
}

func (rt *runtime) stringAt(s *model.Value, i int) (*model.Value, error) {
	if s.Kind != model.KindString {
		return nil, &rtError{msg: "not a string"}
	}
	runes := []rune(s.Str)
	if i < 0 || i >= len(runes) {
		return nil, &rtError{msg: "index out of range"}
	}
	return model.NewString(string(runes[i])), nil
}
