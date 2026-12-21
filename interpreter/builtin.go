package interpreter

import (
	"fmt"
	"sort"
	"strings"

	"github.com/gremour/grife/model"
)

// stringsJoin / prefix helpers let call.go avoid importing strings twice.
func stringsJoin(parts []string, sep string) string { return strings.Join(parts, sep) }
func stringsHasPrefix(s, p string) bool             { return strings.HasPrefix(s, p) }
func stringsHasSuffix(s, p string) bool             { return strings.HasSuffix(s, p) }
func stringsContains(s, p string) bool              { return strings.Contains(s, p) }
func stringsSplit(s, p string) []string             { return strings.Split(s, p) }

// strq wraps a string in Go quotes for error/name formatting.
func strq(s string) string { return fmt.Sprintf("%q", s) }

// builtinNames is the set of names resolvable as built-in functions (priority
// 3 in name resolution).
var builtinNames = map[string]bool{
	"len": true, "sum": true, "clone": true, "deep_clone": true, "deep_equals": true,
	"is_array": true, "is_function": true, "type_of": true, "int": true, "float": true,
	"str": true, "bool": true, "keys": true, "get": true, "set": true,
	"contains": true, "debug": true, "print": true, "find_by_ancestor": true,
	"get_all_objects": true, "decline_ru": true, "id": true,
	"arr": true, "exit": true, "error": true, "undo": true,
}

// IsBuiltin reports whether name is a built-in function.
func IsBuiltin(name string) bool { return builtinNames[name] }

// callBuiltin invokes a built-in function by name (also the `builtin.x`
// escape). It does not resolve user names.
func (rt *runtime) callBuiltin(pos model.Pos, name string, args []*model.Value) (*model.Value, error) {
	switch name {
	case "len":
		if len(args) != 1 {
			return nil, rt.errorf(pos, "len expects 1 argument")
		}
		return rt.builtinLen(args[0])
	case "sum":
		if len(args) != 1 {
			return nil, rt.errorf(pos, "sum expects 1 argument")
		}
		return rt.builtinSum(pos, args[0])
	case "clone":
		if len(args) != 1 {
			return nil, rt.errorf(pos, "clone expects 1 argument")
		}
		return rt.builtinClone(pos, args[0])
	case "deep_clone":
		if len(args) != 1 {
			return nil, rt.errorf(pos, "deep_clone expects 1 argument")
		}
		return rt.builtinDeepClone(pos, args[0])
	case "deep_equals":
		if len(args) != 2 {
			return nil, rt.errorf(pos, "deep_equals expects 2 arguments")
		}
		return model.NewBool(rt.deepEquals(args[0], args[1])), nil
	case "is_array":
		if len(args) != 1 {
			return nil, rt.errorf(pos, "is_array expects 1 argument")
		}
		return model.NewBool(args[0].Kind == model.KindArray), nil
	case "is_function":
		if len(args) != 1 {
			return nil, rt.errorf(pos, "is_function expects 1 argument")
		}
		return model.NewBool(args[0].Kind == model.KindFunction), nil
	case "arr":
		if len(args) != 1 {
			return nil, rt.errorf(pos, "arr expects 1 argument")
		}
		return rt.builtinArr(args[0])
	case "type_of":
		if len(args) != 1 {
			return nil, rt.errorf(pos, "type_of expects 1 argument")
		}
		return rt.builtinTypeOf(args[0])
	case "int":
		return rt.builtinInt(pos, args)
	case "float":
		return rt.builtinFloat(pos, args)
	case "str":
		if len(args) != 1 {
			return nil, rt.errorf(pos, "str expects 1 argument")
		}
		s, err := rt.toString(args[0])
		if err != nil {
			return nil, rt.errorf(pos, "%s", err.Error())
		}
		return model.NewString(s), nil
	case "bool":
		if len(args) != 1 {
			return nil, rt.errorf(pos, "bool expects 1 argument")
		}
		return rt.builtinBool(pos, args[0])
	case "keys":
		if len(args) != 1 {
			return nil, rt.errorf(pos, "keys expects 1 argument")
		}
		return rt.builtinKeys(pos, args[0])
	case "get":
		if len(args) != 2 {
			return nil, rt.errorf(pos, "get expects (obj, key)")
		}
		return rt.builtinGet(pos, args[0], args[1])
	case "set":
		if len(args) != 3 {
			return nil, rt.errorf(pos, "set expects (obj, key, value)")
		}
		if err := rt.builtinSet(pos, args[0], args[1], args[2]); err != nil {
			return nil, rt.errorf(pos, "%s", err.Error())
		}
		return model.NewValueNone(), nil
	case "contains":
		if len(args) != 2 {
			return nil, rt.errorf(pos, "contains expects (obj, key)")
		}
		return model.NewBool(rt.builtinContains(pos, args[0], args[1])), nil
	case "debug":
		if len(args) == 0 {
			return model.NewValueNone(), nil
		}
		s, err := rt.toString(args[0])
		if err != nil {
			return nil, rt.errorf(pos, "%s", err.Error())
		}
		rt.dbg = append(rt.dbg, s)
		return model.NewValueNone(), nil
	case "print":
		if len(args) == 0 {
			return model.NewValueNone(), nil
		}
		s, err := rt.toString(args[0])
		if err != nil {
			return nil, rt.errorf(pos, "%s", err.Error())
		}
		rt.prt = append(rt.prt, s)
		return model.NewValueNone(), nil
	case "exit":
		// Request the game to end after the current command finishes. It signals
		// via the runtime flag (flushed through EvaluateRun); the verb that calls
		// it typically ends up with Exit=true in the executor's Result and the
		// player stops the loop. exit() itself yields no value.
		rt.exited = true
		return model.NewValueNone(), nil
	case "undo":
		// Request to roll the state back to the start of the previous turn. The
		// request is signalled via the runtime flag and acted on by the executor
		// after the run completes (so evaluation never holds stale object
		// pointers into a replaced state). undo() returns whether a rollback is
		// possible: it peeks the session turn history and, if there is nothing
		// to undo, leaves the flag unset and returns false so the caller can
		// phrase a "nothing to undo" message. It is a state mutation, so it is
		// rejected from a lazy (read-only) snippet.
		if len(args) != 0 {
			return nil, rt.errorf(pos, "undo expects 0 arguments")
		}
		if err := rt.guardWrite(pos); err != nil {
			return nil, err
		}
		if rt.st.History == nil || !rt.st.History.CanUndo() {
			return model.NewBool(false), nil
		}
		rt.undo = true
		return model.NewBool(true), nil
	case "error":
		// Signal a runtime/logic error in the script, e.g. when a field the
		// author expected to be filled is missing. Unlike an engine-level runtime
		// error this does not abort evaluation: it records the message (keeping
		// the FIRST call's text if error() is invoked several times in one
		// evaluate run) and, when the run completes, evaluate returns it as a
		// non-nil error so the executor surfaces it for the author to fix the
		// game logic. error() itself yields no value.
		if len(args) != 1 {
			return nil, rt.errorf(pos, "error expects 1 argument")
		}
		s, err := rt.toString(args[0])
		if err != nil {
			return nil, rt.errorf(pos, "%s", err.Error())
		}
		if rt.logicErr == nil {
			rt.logicErr = rt.errorf(pos, "%s", s)
		}
		return model.NewValueNone(), nil
	case "find_by_ancestor":
		if len(args) != 1 {
			return nil, rt.errorf(pos, "find_by_ancestor expects 1 argument")
		}
		return rt.builtinFindByAncestor(pos, args[0])
	case "get_all_objects":
		if len(args) != 0 {
			return nil, rt.errorf(pos, "get_all_objects expects 0 arguments")
		}
		return rt.builtinGetAllObjects()
	case "decline_ru":
		return rt.builtinDeclineRu(pos, args)
	case "id":
		if len(args) != 1 {
			return nil, rt.errorf(pos, "id expects 1 argument")
		}
		return rt.builtinID(pos, args[0])
	default:
		return nil, rt.errorf(pos, "unknown built-in %q", name)
	}
}

func (rt *runtime) builtinArr(v *model.Value) (*model.Value, error) {
	// An array stays an array; `none` passes through unchanged so an undeclared
	// (optional) field stays detectable as no value.
	if v.Kind == model.KindArray || v.Kind == model.KindNone {
		return v, nil
	}
	// Any other single value becomes a one-element array typed with its kind.
	return model.NewArray([]*model.Value{v}, v.Kind), nil
}

func (rt *runtime) builtinLen(v *model.Value) (*model.Value, error) {
	switch v.Kind {
	case model.KindArray:
		return model.NewInt(int64(len(v.Array))), nil
	case model.KindNone:
		// `len(none)` is 0: an undeclared optional collection is empty.
		return model.NewInt(0), nil
	case model.KindString:
		return model.NewInt(int64(len([]rune(v.Str)))), nil
	case model.KindDict:
		return model.NewInt(int64(len(v.Dict))), nil
	case model.KindRef:
		if obj := rt.st.Get(v.Ref); obj != nil {
			return model.NewInt(int64(len(obj.Fields))), nil
		}
		return nil, &rtError{msg: "unknown object " + strq(v.Ref)}
	default:
		return nil, &rtError{msg: "len requires an array, string or dictionary"}
	}
}

func (rt *runtime) builtinSum(pos model.Pos, v *model.Value) (*model.Value, error) {
	if v.Kind != model.KindArray {
		return nil, rt.errorf(pos, "sum requires an array")
	}
	if len(v.Array) == 0 {
		return model.NewInt(0), nil
	}
	if v.Array[0].Kind == model.KindInt {
		var total int64
		for _, e := range v.Array {
			if e.Kind != model.KindInt {
				return nil, rt.errorf(pos, "sum of an int[] must contain only ints")
			}
			total += e.Int
		}
		return model.NewInt(total), nil
	}
	if v.Array[0].Kind == model.KindFloat {
		var total float64
		for _, e := range v.Array {
			if e.Kind != model.KindFloat {
				return nil, rt.errorf(pos, "sum of a float[] must contain only floats")
			}
			total += e.Float
		}
		return model.NewFloat(total), nil
	}
	return nil, rt.errorf(pos, "sum requires an array of numbers")
}

// builtinClone makes a new object instance of a world object: it allocates a
// fresh object under a generated ID (base + next-free N, e.g. "ammo1") that
// copies the source's OWN fields but keeps the source's PARENT chain by
// reference. Inheritance stays a link, so later edits to the source's own
// fields do not affect existing instances. Cloning a non-object value deep-copies
// it (a plain value, no object creation).
func (rt *runtime) builtinClone(pos model.Pos, v *model.Value) (*model.Value, error) {
	if v.Kind != model.KindRef {
		return cloneValue(v), nil
	}
	src := rt.st.Get(v.Ref)
	if src == nil {
		return nil, rt.errorf(pos, "unknown object %s", strq(v.Ref))
	}
	return rt.instantiate(pos, src, true)
}

// builtinDeepClone makes a fully independent snapshot: a fresh object with a
// generated ID whose fields are a resolved copy of the source (inherited fields
// included) and no parents, breaking the inheritance chain entirely. Non-object
// values are deep-copied.
func (rt *runtime) builtinDeepClone(pos model.Pos, v *model.Value) (*model.Value, error) {
	if v.Kind != model.KindRef {
		return cloneValue(v), nil
	}
	src := rt.st.Get(v.Ref)
	if src == nil {
		return nil, rt.errorf(pos, "unknown object %s", strq(v.Ref))
	}
	return rt.instantiate(pos, src, false)
}

// instantiate registers a new object in the state and returns a reference to it.
// With keepParents it copies the source's own fields and keeps its parent chain;
// otherwise it resolves the merged field map (inherited fields included) and
// drops all parents. Creating an object is a state mutation, so a lazy (read-only)
// snippet is rejected.
func (rt *runtime) instantiate(pos model.Pos, src *model.Object, keepParents bool) (*model.Value, error) {
	if err := rt.guardWrite(pos); err != nil {
		return nil, err
	}
	fields := make(map[string]*model.Value)
	var parents []string
	if keepParents {
		parents = append(parents, src.Parents...)
		for k, v := range src.Fields {
			fields[k] = cloneValue(v)
		}
	} else {
		rt.collectFields(src, fields)
		for k, v := range fields {
			fields[k] = cloneValue(v)
		}
	}
	o := model.NewObject(rt.st.NextObjectID(src.ID), parents)
	o.Fields = fields
	if len(src.Shadow) > 0 {
		o.Shadow = make(map[string]*model.Value, len(src.Shadow))
		for k, v := range src.Shadow {
			o.Shadow[k] = cloneValue(v)
		}
	}
	rt.st.Add(o)
	return model.NewRef(o.ID), nil
}

// collectFields walks the parent chain left-to-right so own fields override
// inherited ones, collecting the merged field map.
func (rt *runtime) collectFields(obj *model.Object, acc map[string]*model.Value) {
	// Walk parents first so own fields override inherited ones.
	for _, p := range obj.Parents {
		if parent := rt.st.Get(p); parent != nil {
			rt.collectFields(parent, acc)
		}
	}
	for k, v := range obj.Fields {
		acc[k] = v
	}
}

func cloneValue(v *model.Value) *model.Value {
	switch v.Kind {
	case model.KindArray:
		elems := make([]*model.Value, len(v.Array))
		for i, e := range v.Array {
			elems[i] = cloneValue(e)
		}
		return model.NewArray(elems, v.ElemKind)
	case model.KindDict:
		d := &model.Value{Kind: model.KindDict, Dict: make(map[string]*model.Value, len(v.Dict))}
		for k, e := range v.Dict {
			d.Dict[k] = cloneValue(e)
		}
		return d
	default:
		c := *v
		return &c
	}
}

func (rt *runtime) builtinTypeOf(v *model.Value) (*model.Value, error) {
	// type_of reports the ELEMENT type for arrays.
	k := v.Kind
	if k == model.KindArray {
		k = v.ElemKind
	}
	if k == model.KindNone {
		return model.NewString("none"), nil
	}
	return model.NewString(k.String()), nil
}

func (rt *runtime) builtinInt(pos model.Pos, args []*model.Value) (*model.Value, error) {
	if len(args) != 1 {
		return nil, rt.errorf(pos, "int expects 1 argument")
	}
	v := args[0]
	switch v.Kind {
	case model.KindInt:
		return model.NewInt(v.Int), nil
	case model.KindFloat:
		return model.NewInt(int64(v.Float)), nil
	case model.KindString:
		var x int64
		if _, err := fmt.Sscanf(strings.TrimSpace(v.Str), "%d", &x); err != nil {
			return nil, rt.errorf(pos, "cannot parse %q as int", v.Str)
		}
		return model.NewInt(x), nil
	default:
		return nil, rt.errorf(pos, "cannot convert %s to int", v.Kind)
	}
}

func (rt *runtime) builtinFloat(pos model.Pos, args []*model.Value) (*model.Value, error) {
	if len(args) != 1 {
		return nil, rt.errorf(pos, "float expects 1 argument")
	}
	v := args[0]
	switch v.Kind {
	case model.KindFloat:
		return model.NewFloat(v.Float), nil
	case model.KindInt:
		return model.NewFloat(float64(v.Int)), nil
	case model.KindString:
		var x float64
		if _, err := fmt.Sscanf(strings.TrimSpace(v.Str), "%g", &x); err != nil {
			return nil, rt.errorf(pos, "cannot parse %q as float", v.Str)
		}
		return model.NewFloat(x), nil
	default:
		return nil, rt.errorf(pos, "cannot convert %s to float", v.Kind)
	}
}

func (rt *runtime) builtinBool(pos model.Pos, v *model.Value) (*model.Value, error) {
	switch v.Kind {
	case model.KindBool:
		return model.NewBool(v.Bool), nil
	case model.KindInt:
		return model.NewBool(v.Int != 0), nil
	case model.KindFloat:
		return model.NewBool(v.Float != 0), nil
	case model.KindString:
		return model.NewBool(v.Str != ""), nil
	case model.KindNone:
		return model.NewBool(false), nil
	default:
		return nil, rt.errorf(pos, "cannot convert %s to bool", v.Kind)
	}
}

func (rt *runtime) builtinKeys(pos model.Pos, v *model.Value) (*model.Value, error) {
	var keys []string
	switch v.Kind {
	case model.KindDict:
		keys = make([]string, 0, len(v.Dict))
		for k := range v.Dict {
			keys = append(keys, k)
		}
	case model.KindRef:
		obj := rt.st.Get(v.Ref)
		if obj == nil {
			return nil, rt.errorf(pos, "unknown object %q", v.Ref)
		}
		keys = make([]string, 0, len(obj.Fields))
		for k := range obj.Fields {
			keys = append(keys, k)
		}
	default:
		return nil, rt.errorf(pos, "keys requires a dictionary or object")
	}
	sort.Strings(keys)
	elems := make([]*model.Value, len(keys))
	for i, k := range keys {
		elems[i] = model.NewString(k)
	}
	return model.NewArray(elems, model.KindString), nil
}

func (rt *runtime) builtinGet(pos model.Pos, obj, key *model.Value) (*model.Value, error) {
	if key.Kind != model.KindString {
		return nil, rt.errorf(pos, "get key must be a string")
	}
	v, err := rt.indexGet(obj, key)
	if err != nil {
		// get returns an error for a missing key (runtime), like index access.
		return nil, rt.errorf(pos, "%s", err.Error())
	}
	return v, nil
}

func (rt *runtime) builtinSet(pos model.Pos, obj, key, val *model.Value) error {
	if key.Kind != model.KindString {
		return &rtError{msg: "set key must be a string"}
	}
	return rt.writeField(pos, obj, key.Str, val)
}

func (rt *runtime) builtinContains(pos model.Pos, obj, key *model.Value) bool {
	if key.Kind != model.KindString {
		return false
	}
	switch obj.Kind {
	case model.KindDict:
		_, ok := obj.Dict[key.Str]
		return ok
	case model.KindRef:
		o := rt.st.Get(obj.Ref)
		if o == nil {
			return false
		}
		_, ok := rt.st.Lookup(o, key.Str)
		return ok
	}
	return false
}

func (rt *runtime) builtinFindByAncestor(pos model.Pos, proto *model.Value) (*model.Value, error) {
	var protoID string
	switch proto.Kind {
	case model.KindRef:
		protoID = proto.Ref
	default:
		return nil, rt.errorf(pos, "find_by_ancestor expects an object")
	}
	ids := make([]string, 0, 8)
	for _, o := range rt.st.Objects() {
		if rt.isDescendantOf(o, protoID) {
			ids = append(ids, o.ID)
		}
	}
	sort.Strings(ids)
	elems := make([]*model.Value, len(ids))
	for i, id := range ids {
		elems[i] = model.NewRef(id)
	}
	return model.NewArray(elems, model.KindRef), nil
}

// isDescendantOf reports whether o (transitively) inherits from protoID.
func (rt *runtime) isDescendantOf(o *model.Object, protoID string) bool {
	for _, p := range o.Parents {
		if p == protoID || (rt.st.Get(p) != nil && rt.isDescendantOf(rt.st.Get(p), protoID)) {
			return true
		}
	}
	return false
}

// builtinGetAllObjects returns an array of references to every object in the
// state, in insertion order. It is the "everything" mirror of
// find_by_ancestor(proto): the caller (e.g. the `on_compile` hook) filters for
// what it needs. Service objects (`*game`, `verb`, `*player`, ...) are
// included; hooks typically skip them by requiring a `.name`.
func (rt *runtime) builtinGetAllObjects() (*model.Value, error) {
	objs := rt.st.Objects()
	elems := make([]*model.Value, 0, len(objs))
	for _, o := range objs {
		elems = append(elems, model.NewRef(o.ID))
	}
	return model.NewArray(elems, model.KindRef), nil
}

// builtinID returns the string identifier of an object reference, the mirror of
// `find_by_ancestor`/`get_all_objects`, which yield references. Signature:
// id(obj) -> string.
func (rt *runtime) builtinID(pos model.Pos, v *model.Value) (*model.Value, error) {
	switch v.Kind {
	case model.KindRef:
		return model.NewString(v.Ref), nil
	default:
		return nil, rt.errorf(pos, "id expects an object")
	}
}

// builtinDeclineRu produces one grammatical-case form of a Russian word from
// its nominative. Signature: decline_ru(word, case[, gender[, anima]])). `word`
// is a single token (a `word` object's `.name`, or an item's `.name`); `case` is
// one of "rod"/"dat"/"vin"/"tv"/"pr" ("im" returns the word unchanged — the
// nominative is the base form). `gender` is optional; when absent (or `none`)
// it is guessed from the ending. `anima` is optional and defaults to false: when
// true, a masculine word's accusative takes the genitive form (волк→волка,
// серый→серого) instead of the default inanimate nominative. Part of speech
// (adjective vs noun) is guessed from the ending; see interpreter/decline.go.
func (rt *runtime) builtinDeclineRu(pos model.Pos, args []*model.Value) (*model.Value, error) {
	if len(args) < 2 || len(args) > 4 {
		return nil, rt.errorf(pos, "decline_ru expects 2 to 4 arguments (word, case, gender, anima)")
	}
	word := args[0]
	if word.Kind != model.KindString {
		return nil, rt.errorf(pos, "decline_ru word must be a string")
	}
	cc := args[1]
	if cc.Kind != model.KindString {
		return nil, rt.errorf(pos, "decline_ru case must be a string")
	}
	var gender byte
	if len(args) >= 3 {
		g := args[2]
		if g.Kind == model.KindString {
			switch g.Str {
			case "m":
				gender = 'm'
			case "f":
				gender = 'f'
			case "n":
				gender = 'n'
			default:
				return nil, rt.errorf(pos, "decline_ru gender must be \"m\", \"f\" or \"n\"")
			}
		}
		// none or a non-string gender is treated as "guess".
	}
	var anima bool
	if len(args) >= 4 {
		a := args[3]
		if a.Kind == model.KindBool {
			anima = a.Bool
		}
		// none or a non-bool anima is treated as "not animate".
	}
	return model.NewString(declineRu(word.Str, cc.Str, gender, anima)), nil
}

// deep_equals compares values structurally (recursively), unlike `==` which is
// reference equality for arrays/dicts.
func (rt *runtime) deepEquals(a, b *model.Value) bool {
	if a.Kind != b.Kind {
		// numeric cross-type: int vs float not equal, matching strictness.
		return false
	}
	switch a.Kind {
	case model.KindNone:
		return true
	case model.KindInt:
		return a.Int == b.Int
	case model.KindFloat:
		return a.Float == b.Float
	case model.KindBool:
		return a.Bool == b.Bool
	case model.KindString:
		return a.Str == b.Str
	case model.KindRef:
		return a.Ref == b.Ref
	case model.KindArray:
		if len(a.Array) != len(b.Array) {
			return false
		}
		for i := range a.Array {
			if !rt.deepEquals(a.Array[i], b.Array[i]) {
				return false
			}
		}
		return true
	case model.KindDict:
		if len(a.Dict) != len(b.Dict) {
			return false
		}
		for k, av := range a.Dict {
			bv, ok := b.Dict[k]
			if !ok || !rt.deepEquals(av, bv) {
				return false
			}
		}
		return true
	}
	return a == b
}
