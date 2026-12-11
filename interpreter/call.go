package interpreter

import (
	"github.com/gremour/grife/model"
)

// evalCall dispatches a function/method call: `builtin.x(...)` escape, a method
// on a receiver (array/string/object), a user `=>` function, or a built-in.
func (rt *runtime) evalCall(n *model.Call, env *env) (*model.Value, error) {
	// Resolve arguments lazily? Grife is strict — evaluate all arguments up
	// front, except that methods receive the receiver from the callee shape.
	args := make([]*model.Value, len(n.Args))
	for i, a := range n.Args {
		v, err := rt.evalExpr(a, env)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}

	// `builtin.name(...)`: an explicit escape to the real built-in regardless of
	// shadowing. It never resolves an object/function of that name.
	if sel, ok := n.Fn.(*model.Select); ok {
		if base, ok := sel.X.(*model.Ident); ok && base.Name == "builtin" {
			return rt.callBuiltin(n.Pos, sel.Name, args)
		}
		// A method call on a receiver: evaluate the receiver, then dispatch.
		recv, err := rt.evalExpr(sel.X, env)
		if err != nil {
			return nil, err
		}
		return rt.callMethod(n, recv, sel.Name, args)
	}

	// `.method(...)`: the receiver is the current object.
	if fr, ok := n.Fn.(*model.FieldRef); ok {
		if rt.base == nil {
			return nil, rt.errorf(n.Pos, "no base object for method %q", fr.Name)
		}
		v, ok := rt.st.Lookup(rt.base, fr.Name)
		if !ok {
			return nil, rt.errorf(n.Pos, "object has no method %q", fr.Name)
		}
		return rt.callValue(n.Pos, rt.base, v, args)
	}

	// A bare callee: a user function, a built-in, or an object/function value.
	// A bare name that is a built-in (and not shadowed by a local, object or
	// function) is dispatched directly.
	if id, ok := n.Fn.(*model.Ident); ok {
		if v, found := env.lookup(id.Name); found {
			return rt.callValue(n.Pos, rt.base, v, args)
		}
		if rt.st.Get(id.Name) != nil {
			// An object used as a callable is not directly callable.
			return nil, rt.errorf(n.Pos, "object %q is not a function", id.Name)
		}
		if fn, ok := rt.st.Functions()[id.Name]; ok {
			return rt.callValue(n.Pos, rt.base, fn, args)
		}
		if IsBuiltin(id.Name) {
			return rt.callBuiltin(n.Pos, id.Name, args)
		}
		return nil, rt.errorf(id.Pos, "undefined name %q", id.Name)
	}

	callee, err := rt.evalExpr(n.Fn, env)
	if err != nil {
		return nil, err
	}
	return rt.callValue(n.Pos, rt.base, callee, args)
}

// callMethod dispatches a method call on a runtime receiver. `builtin.*` was
// already handled: this handles array/string/object methods and field-stored
// functions (e.g. `verb.action(...)`).
func (rt *runtime) callMethod(n *model.Call, recv *model.Value, name string, args []*model.Value) (*model.Value, error) {
	switch recv.Kind {
	case model.KindArray:
		return rt.arrayMethod(name, recv, args)
	case model.KindString:
		return rt.stringMethod(name, recv, args)
	case model.KindRef:
		// `obj.someField(...)`: a field holding a function value, invoked with
		// the receiver object as base.
		obj := rt.st.Get(recv.Ref)
		if obj == nil {
			return nil, rt.errorf(n.Pos, "unknown object %q", recv.Ref)
		}
		v, ok := rt.st.Lookup(obj, name)
		if !ok {
			return nil, rt.errorf(n.Pos, "object %q has no member %q", recv.Ref, name)
		}
		return rt.callValue(n.Pos, obj, v, args)
	case model.KindDict:
		v, ok := recv.Dict[name]
		if !ok {
			return nil, rt.errorf(n.Pos, "dictionary has no member %q", name)
		}
		return rt.callValue(n.Pos, rt.dictObject(recv), v, args)
	default:
		return nil, rt.errorf(n.Pos, "cannot call method %q on a %s", name, recv.Kind)
	}
}

// callValue invokes a function value (KindFunction) or, if the value is not a
// function, reports an error. base is the receiver object bound to `.`.
func (rt *runtime) callValue(pos model.Pos, base *model.Object, v *model.Value, args []*model.Value) (*model.Value, error) {
	if v.Kind != model.KindFunction {
		return nil, rt.errorf(pos, "value is not a function")
	}
	if v.Fn.BodyAst == nil {
		return nil, rt.errorf(pos, "function body not parsed")
	}
	// Evaluate the body with the receiver as base and the params bound. The
	// read-only guard is transitive: a function invoked from a lazy template
	// runs lazily too, so a lazy snippet cannot mutate state through a called
	// `=>` function. If the body fails, prepend this caller's owner path so the
	// error accumulates the full call chain `kitchen.desc -> myFn -> myFn2`
	// (the deepest body's own path is already in the message).
	val, dbg, prt, err := EvaluateArgs(rt.st, base, v.Fn.BodyAst, v.Fn.Params, args, rt.lazy)
	rt.dbg = append(rt.dbg, dbg...)
	rt.prt = append(rt.prt, prt...)
	if err != nil {
		return nil, rt.annotate(pos, err)
	}
	return val, nil
}

// annotate threads a nested runtime error up the call chain, prepending the
// current caller's owner path (`rt.path`) in front of the already-built trace so
// the final message reads `outer -> ... -> innermost: pos: cause`.
func (rt *runtime) annotate(pos model.Pos, err error) error {
	re, ok := err.(*rtError)
	if !ok || rt.path == "" {
		return err
	}
	re.msg = rt.path + " -> " + re.msg
	return re
}

// dictObject adapts a KindDict value so `.` resolves to it inside a called
// function. A function stored in a dict field acts on that dict.
func (rt *runtime) dictObject(d *model.Value) *model.Object {
	obj := model.NewObject("", nil)
	for k, v := range d.Dict {
		obj.Fields[k] = v
	}
	return obj
}

func (rt *runtime) arrayMethod(name string, arr *model.Value, args []*model.Value) (*model.Value, error) {
	switch name {
	case "append":
		if len(args) != 1 {
			return nil, &rtError{msg: "append expects 1 argument"}
		}
		if err := rt.checkElemType(arr, args[0]); err != nil {
			return nil, err
		}
		arr.Array = append(arr.Array, args[0])
		if arr.ElemKind == model.KindNone && args[0].Kind != model.KindNone {
			arr.ElemKind = args[0].Kind
		}
		return arr, nil
	case "insertAt":
		if len(args) != 2 {
			return nil, &rtError{msg: "insertAt expects (index, value)"}
		}
		i, err := asIndex(args[0])
		if err != nil {
			return nil, err
		}
		if err := rt.checkElemType(arr, args[1]); err != nil {
			return nil, err
		}
		if i < 0 || i > len(arr.Array) {
			return nil, &rtError{msg: "insertAt index out of range"}
		}
		arr.Array = append(arr.Array, nil)
		copy(arr.Array[i+1:], arr.Array[i:])
		arr.Array[i] = args[1]
		if arr.ElemKind == model.KindNone && args[1].Kind != model.KindNone {
			arr.ElemKind = args[1].Kind
		}
		return arr, nil
	case "removeAt":
		if len(args) != 1 {
			return nil, &rtError{msg: "removeAt expects 1 argument"}
		}
		i, err := asIndex(args[0])
		if err != nil {
			return nil, err
		}
		if i < 0 || i >= len(arr.Array) {
			return nil, &rtError{msg: "removeAt index out of range"}
		}
		arr.Array = append(arr.Array[:i], arr.Array[i+1:]...)
		return arr, nil
	case "remove":
		if len(args) != 1 {
			return nil, &rtError{msg: "remove expects 1 argument"}
		}
		for i, v := range arr.Array {
			eq, err := rt.rawEqual(v, args[0])
			if err != nil {
				continue
			}
			if eq {
				arr.Array = append(arr.Array[:i], arr.Array[i+1:]...)
				return arr, nil
			}
		}
		return arr, nil
	case "join":
		if len(args) != 1 {
			return nil, &rtError{msg: "join expects 1 argument"}
		}
		sep := args[0]
		if sep.Kind != model.KindString {
			return nil, &rtError{msg: "join separator must be a string"}
		}
		parts := make([]string, len(arr.Array))
		for i, v := range arr.Array {
			s, err := rt.toString(v)
			if err != nil {
				return nil, err
			}
			parts[i] = s
		}
		return model.NewString(stringsJoin(parts, sep.Str)), nil
	default:
		return nil, &rtError{msg: "unknown array method " + strq(name)}
	}
}

func (rt *runtime) checkElemType(arr *model.Value, v *model.Value) error {
	if arr.ElemKind == model.KindNone || v.Kind == model.KindNone || v.Kind == arr.ElemKind {
		return nil
	}
	return &rtError{msg: "cannot store a " + v.Kind.String() + " in a " + arr.ElemKind.String() + "[]"}
}

// stringMethod dispatches string methods: startsWith, endsWith, contains,
// split.
func (rt *runtime) stringMethod(name string, s *model.Value, args []*model.Value) (*model.Value, error) {
	if len(args) != 1 {
		return nil, &rtError{msg: "string method " + strq(name) + " expects 1 argument"}
	}
	a := args[0]
	if a.Kind != model.KindString {
		return nil, &rtError{msg: "string method argument must be a string"}
	}
	switch name {
	case "startsWith":
		return model.NewBool(stringsHasPrefix(s.Str, a.Str)), nil
	case "endsWith":
		return model.NewBool(stringsHasSuffix(s.Str, a.Str)), nil
	case "contains":
		return model.NewBool(stringsContains(s.Str, a.Str)), nil
	case "split":
		parts := stringsSplit(s.Str, a.Str)
		elems := make([]*model.Value, len(parts))
		for i, p := range parts {
			elems[i] = model.NewString(p)
		}
		return model.NewArray(elems, model.KindString), nil
	default:
		return nil, &rtError{msg: "unknown string method " + strq(name)}
	}
}

func asIndex(v *model.Value) (int, error) {
	if v.Kind != model.KindInt {
		return 0, &rtError{msg: "index must be int, got " + v.Kind.String()}
	}
	return int(v.Int), nil
}
