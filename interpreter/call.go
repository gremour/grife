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
		// A collection-mutation method on a lone (non-array) value is coerced to
		// a one-element array and the result is written back to the receiver's
		// lvalue, so `inv.remove(x)` / `inv.append(x)` on a field declared as a
		// bare `@ref` persist. Mirrors the `in` operator's single-value handling.
		if arrayMutation(sel.Name) && recv.Kind != model.KindArray {
			return rt.mutateCoercedCollection(n.Pos, sel.X, env, recv, sel.Name, args)
		}
		return rt.callMethod(n, recv, sel.Name, args)
	}

	// `.method(...)`: the receiver is the current object.
	if fr, ok := n.Fn.(*model.FieldRef); ok {
		if rt.base == nil {
			return nil, rt.errorf(n.Pos, "no base object for method %q", fr.Name)
		}
		if handled, v, err := rt.refMethod(fr.Name, rt.base, args); handled {
			return v, err
		}
		v, ok := rt.st.Lookup(rt.base, fr.Name)
		if !ok {
			return nil, rt.errorf(n.Pos, "object has no method %q", fr.Name)
		}
		return rt.callMethodValue(n.Pos, rt.base, fr.Name, v, args)
	}

	// A bare callee: a user function, a built-in, or an object/function value.
	// `super` is reserved: a call to it re-dispatches the enclosing method on
	// its ancestor. A bare name that is a built-in (and not shadowed by a local,
	// object or function) is dispatched directly.
	if id, ok := n.Fn.(*model.Ident); ok {
		if id.Name == "super" {
			return rt.runSuper(n.Pos, args)
		}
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
		if _, ok := rt.st.Constants()[id.Name]; ok {
			// A named constant is a simple value, never callable.
			return nil, rt.errorf(n.Pos, "constant %q is not a function", id.Name)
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
		if handled, v, err := rt.refMethod(name, obj, args); handled {
			return v, err
		}
		v, ok := rt.st.Lookup(obj, name)
		if !ok {
			return nil, rt.errorf(n.Pos, "object %q has no member %q", recv.Ref, name)
		}
		return rt.callMethodValue(n.Pos, obj, name, v, args)
	case model.KindDict:
		v, ok := recv.Dict[name]
		if !ok {
			return nil, rt.errorf(n.Pos, "dictionary has no member %q", name)
		}
		return rt.callMethodValue(n.Pos, rt.dictObject(recv), name, v, args)
	default:
		return nil, rt.errorf(n.Pos, "cannot call method %q on a %s", name, recv.Kind)
	}
}

// arrayMutation reports whether name is a collection-mutation method that may
// coerce a lone value into a one-element array.
func arrayMutation(name string) bool {
	switch name {
	case "append", "insertAt", "remove", "removeAt":
		return true
	}
	return false
}

// mutateCoercedCollection implements a collection-mutation call when the
// receiver holds a single non-array value: it wraps the value in a one-element
// array, applies the mutation via arrayMethod, and writes the resulting array
// back to the receiver's lvalue. A field declared as `.inv: @ref` is thus
// promoted to an array on the first mutation (`arr.remove(x)` / `arr.append(x)`
// become meaningful), matching the `in` operator's single-value handling.
func (rt *runtime) mutateCoercedCollection(pos model.Pos, target model.Expr, env *env, recv *model.Value, name string, args []*model.Value) (*model.Value, error) {
	arr := model.NewArray([]*model.Value{recv}, recv.Kind)
	res, err := rt.arrayMethod(name, arr, args)
	if err != nil {
		return nil, err
	}
	if err := rt.writeLValue(target, env, arr); err != nil {
		return nil, err
	}
	return res, nil
}

// callValue invokes a function value (KindFunction) or, if the value is not a
// function, reports an error. base is the receiver object bound to `.`. It is
// used for bare calls (a plain `=>` function); a function invoked as a method
// goes through callMethodValue so it gets its own `super()` context.
func (rt *runtime) callValue(pos model.Pos, base *model.Object, v *model.Value, args []*model.Value) (*model.Value, error) {
	return rt.runFunctionBody(pos, base, v, args, rt.supers)
}

// callMethodValue runs a field-stored function as a method of `name` on `recv`,
// establishing a new `super()` frame so that `super()` inside the body
// re-dispatches `name` on `recv`'s ancestors.
func (rt *runtime) callMethodValue(pos model.Pos, recv *model.Object, name string, v *model.Value, args []*model.Value) (*model.Value, error) {
	supers := append(append([]superFrame{}, rt.supers...), superFrame{name: name, recv: recv, where: recv, args: args})
	return rt.runFunctionBody(pos, recv, v, args, supers)
}

// runFunctionBody is the shared core of callValue/callMethodValue. If v is not
// a parsed function, calling it returns the value itself (so a field holding a
// literal — `kitchen.title()` where `.title = "Кухня"` — yields its value rather
// than an error). Otherwise it evaluates the body with `base` as the receiver
// and `supers` as the super()-context, aggregating the child's debug and print
// output into rt. On failure it annotates the error with this caller's owner
// path so the message accumulates the full call chain.
func (rt *runtime) runFunctionBody(pos model.Pos, base *model.Object, v *model.Value, args []*model.Value, supers []superFrame) (*model.Value, error) {
	if v.Kind != model.KindFunction {
		// A non-function value called with `()` yields its literal value.
		return v, nil
	}
	if v.Fn.BodyAst == nil {
		return nil, rt.errorf(pos, "function body not parsed")
	}
	val, dbg, prt, _, _, err := evaluate(rt.st, base, v.Fn.BodyAst, v.Fn.Params, args, rt.lazy, supers)
	rt.dbg = append(rt.dbg, dbg...)
	rt.prt = append(rt.prt, prt...)
	if err != nil {
		return nil, rt.annotate(pos, err)
	}
	return val, nil
}

// runSuper re-dispatches the enclosing method one step up the inheritance
// chain: the same field name on the nearest ancestor that defines it. It is
// invoked by a `super()` call. With no explicit arguments the method's original
// arguments are forwarded; otherwise the given arguments win. The base body
// runs against the inheritor (`recv`), so relative field reads still resolve
// on the receiver.
//
// If the running field was overridden *in place* with `!obj.field:`, the
// previous directly-declared value was captured as a shadow on the object that
// carries the override (`f.where`). `super()` re-dispatches to that shadow
// first, so an override can extend the original behaviour; only when no shadow
// exists (the field was inherited, or plain) does it fall through to the
// ancestor walk, as before.
func (rt *runtime) runSuper(pos model.Pos, args []*model.Value) (*model.Value, error) {
	if len(rt.supers) == 0 {
		return nil, rt.errorf(pos, "super() used outside of a method")
	}
	f := rt.supers[len(rt.supers)-1]
	callArgs := args
	if len(args) == 0 {
		callArgs = f.args
	}
	if !f.noShadow {
		if sh, ok := f.where.Shadow[f.name]; ok && sh != nil {
			supers := append(append([]superFrame{}, rt.supers...),
				superFrame{name: f.name, recv: f.recv, where: f.where, args: callArgs, noShadow: true})
			return rt.runFunctionBody(pos, f.recv, sh, callArgs, supers)
		}
	}
	for _, p := range f.where.Parents {
		par := rt.st.Get(p)
		if par == nil {
			continue
		}
		if v, ok := rt.st.Lookup(par, f.name); ok {
			supers := append(append([]superFrame{}, rt.supers...),
				superFrame{name: f.name, recv: f.recv, where: par, args: callArgs})
			return rt.runFunctionBody(pos, f.recv, v, callArgs, supers)
		}
	}
	return nil, rt.errorf(pos, "method %q has no `super` (no ancestor defines it)", f.name)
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
	if re.trace == "" {
		re.trace = rt.path
	} else {
		re.trace = rt.path + " -> " + re.trace
	}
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
		// remove removes the first element equal to the argument and returns a
		// bool: true when an element was found and removed, false when the array
		// did not contain the value (a silent no-op on absence).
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
				return model.NewBool(true), nil
			}
		}
		return model.NewBool(false), nil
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

// refMethod dispatches built-in object methods (the object analogue of
// arrayMethod/stringMethod). It returns handled=true when name is a reserved
// object method; the method is dispatched before any field lookup, so a field of
// the same name cannot shadow it (matching how array/string methods behave).
func (rt *runtime) refMethod(name string, obj *model.Object, args []*model.Value) (handled bool, v *model.Value, err error) {
	switch name {
	case "inherits":
		v, err := rt.builtinInherits(obj, args)
		return true, v, err
	default:
		return false, nil, nil
	}
}

// builtinInherits implements `obj.inherits(proto)`: true when obj (transitively)
// inherits from the object proto, i.e. proto is an ancestor of obj.
func (rt *runtime) builtinInherits(obj *model.Object, args []*model.Value) (*model.Value, error) {
	if len(args) != 1 {
		return nil, &rtError{msg: "inherits expects 1 argument (an object)"}
	}
	p := args[0]
	if p.Kind != model.KindRef {
		return nil, &rtError{msg: "inherits expects an object"}
	}
	return model.NewBool(rt.isDescendantOf(obj, p.Ref)), nil
}

func asIndex(v *model.Value) (int, error) {
	if v.Kind != model.KindInt {
		return 0, &rtError{msg: "index must be int, got " + v.Kind.String()}
	}
	return int(v.Int), nil
}
