package model

import (
	"fmt"
	"sort"
	"strings"
)

// Object is one object in the world. Its ID is the name written in grife
// (`room`, `kitchen`). IDs are unique across a state; a repeated declaration is
// an error at parse time.
//
// An Object stores only its own (directly declared) fields. Inherited fields
// are not flattened here: they live in the ancestor objects, and a lookup walks
// the parent chain left-to-right (inheritance is a reference, not a copy).
type Object struct {
	ID      string
	Parents []string // parent object IDs, in declaration order.
	Fields  map[string]*Value

	// Shadow maps an overridden field name to the previous directly-declared
	// value captured when the field was overridden *in place* via `!obj.field:`
	// (see parser.parseOverrideField). It lets `super()` inside the overriding
	// body re-dispatch to the original value. It is nil unless at least one of
	// this object's own fields has been overridden; values are never inherited.
	Shadow map[string]*Value `gob:"shadow,omitempty"`
}

// NewObject creates an object with an empty field map.
func NewObject(id string, parents []string) *Object {
	return &Object{ID: id, Parents: parents, Fields: make(map[string]*Value)}
}

// State is the parsed game state: a set of uniquely-id'd objects, plus the
// explicitly-declared `=>` functions and the named constants. Functions and
// constants live in their own namespaces and may share a name with an object
// (a user function may shadow a builtin; a constant share a name with an
// object/function — resolution priority decides which wins).
type State struct {
	// ObjectMap, FunctionMap and ConstantMap are exported so gob (the
	// serializer) can encode the state directly, without a mirror DTO. Prefer
	// the read accessors (Objects() / Get(), Functions(), Constants()) over
	// touching the maps directly.
	ObjectMap   map[string]*Object `gob:"objectMap"`
	FunctionMap map[string]*Value  `gob:"functionMap"`
	ConstantMap map[string]*Value  `gob:"constantMap"`

	// Sources is the optional source-level debug info: the original lines of
	// every parsed file, keyed by the file name handed to the parser's AddFile.
	// It lets runtime errors be rendered Rust-style (source line + caret) from a
	// deserialized state, mirroring how parse errors already point into the
	// source. It is optional: it may be nil (e.g. stripped from a release build)
	// and is omitted from gob serialization when empty, in which case runtime
	// diagnostics degrade to the plain one-line form.
	Sources map[string][]string `gob:"sources,omitempty"`

	// History is the bounded stack of per-turn state snapshots that the `undo()`
	// builtin rolls back through. It is a first-class field and round-trips with
	// the serializer, so saving and reloading a session keeps what can still be
	// undone. Snapshots on the stack are produced by serializer.MarshalSnapshot,
	// which deliberately leaves this field out of each pre-image: a snapshot must
	// never carry the growing stack back in time (see TurnHistory). A freshly
	// compiled game has nil History — undo history comes into being only when the
	// player starts taking turns.
	History *TurnHistory `gob:"history"`
}

// TurnHistory is the per-session stack of per-turn state snapshots that `undo()`
// rolls back through. It stays on the state and serializes with it, but the
// snapshots themselves are made history-free by MarshalSnapshot. Each snapshot is
// opaque GOB bytes; the fields are exported only so gob can encode the stack.
type TurnHistory struct {
	Limit int      // maximum number of snapshots retained; older ones are evicted.
	Stack [][]byte // snapshots, oldest first.
}

// NewTurnHistory returns an empty history that retains at most limit snapshots.
func NewTurnHistory(limit int) *TurnHistory {
	return &TurnHistory{Limit: limit}
}

// Push records a snapshot, evicting the oldest snapshot when the history is at
// its capacity. Pushing a state that equals the previous one (e.g. a blank or
// no-op turn) is harmless: undoing it restores the same state.
func (h *TurnHistory) Push(snap []byte) {
	h.Stack = append(h.Stack, snap)
	if h.Limit > 0 && len(h.Stack) > h.Limit {
		h.Stack = h.Stack[len(h.Stack)-h.Limit:]
	}
}

// CanUndo reports whether a successful undo is possible. At least two snapshots
// must be stacked: the newest one, taken for the undo command's own turn (which
// is discarded, never replayed), and the one for the turn to roll back to.
func (h *TurnHistory) CanUndo() bool { return len(h.Stack) >= 2 }

// Undo performs one rollback: it discards the newest snapshot (the pre-image of
// the undo command itself — the player asked to undo, not to replay), then pops
// the next snapshot as the state to restore to. It returns that snapshot, or
// (nil, false) when there is nothing to undo.
func (h *TurnHistory) Undo() ([]byte, bool) {
	if len(h.Stack) == 0 {
		return nil, false
	}
	h.Stack = h.Stack[:len(h.Stack)-1]
	if len(h.Stack) == 0 {
		return nil, false
	}
	target := h.Stack[len(h.Stack)-1]
	h.Stack = h.Stack[:len(h.Stack)-1]
	return target, true
}

// NewState returns an empty state.
func NewState() *State {
	return &State{
		ObjectMap:   make(map[string]*Object),
		FunctionMap: make(map[string]*Value),
		ConstantMap: make(map[string]*Value),
	}
}

// AddConstant registers a named compile-time constant under the given name.
func (s *State) AddConstant(name string, v *Value) { s.ConstantMap[name] = v }

// Constants returns the state's declared constants.
func (s *State) Constants() map[string]*Value { return s.ConstantMap }

// AddFunction registers a top-level `=>` function under the given name.
func (s *State) AddFunction(name string, v *Value) { s.FunctionMap[name] = v }

// Functions returns the state's declared functions, sorted by name.
func (s *State) Functions() map[string]*Value { return s.FunctionMap }

// Objects returns all objects in the state, sorted by ID so iteration and
// presentation are deterministic.
func (s *State) Objects() []*Object {
	objs := make([]*Object, 0, len(s.ObjectMap))
	for _, o := range s.ObjectMap {
		objs = append(objs, o)
	}
	sort.Slice(objs, func(i, j int) bool { return objs[i].ID < objs[j].ID })
	return objs
}

// Get returns the object with the given ID, or nil if it does not exist.
func (s *State) Get(id string) *Object { return s.ObjectMap[id] }

// Add stores an object in the state. The parser uses this as it builds the
// intermediate state; Finalize then validates it.
func (s *State) Add(o *Object) { s.ObjectMap[o.ID] = o }

// NextObjectID returns a fresh object ID derived from base by appending the
// smallest positive integer not already an object ID, e.g. base "ammo" yields
// "ammo1", then "ammo2", and so on. The base itself is never returned, so a
// runtime instance never collides with a declared object. This is how dynamic
// object creation (`object`, `clone`, `deep_clone`) names its new objects.
func (s *State) NextObjectID(base string) string {
	for n := 1; ; n++ {
		id := fmt.Sprintf("%s%d", base, n)
		if s.ObjectMap[id] == nil {
			return id
		}
	}
}

// lookupOwn returns the field value if defined on o itself, else explores the
// parent chain left-to-right. It returns nil if the field is not found. A nil
// parent (referencing a missing object) terminates the search.
func (s *State) lookup(o *Object, field string) *Value {
	if v, ok := o.Fields[field]; ok {
		return v
	}
	for _, p := range o.Parents {
		parent := s.ObjectMap[p]
		if parent == nil {
			return nil
		}
		if v := s.lookup(parent, field); v != nil {
			return v
		}
	}
	return nil
}

// Lookup returns the value of `field` on `o`, searching the object itself and
// then its ancestors left-to-right (leftmost wins). It returns (nil, false) if
// the field is not defined anywhere in the chain.
func (s *State) Lookup(o *Object, field string) (*Value, bool) {
	v := s.lookup(o, field)
	return v, v != nil
}

// String renders the state in a deterministic, human-readable form. Objects are
// printed in ID order; each object's parents and own fields are shown, with the
// fields sorted by name. This presentation is intended for debugging and for
// example tests, hence its stable shape.
func (s *State) String() string {
	var sb strings.Builder
	objs := s.Objects()
	for i, o := range objs {
		if i > 0 {
			sb.WriteString("\n")
		}
		sb.WriteString(o.ID)
		sb.WriteString(":")
		if len(o.Parents) > 0 {
			sb.WriteString(" ")
			for i, p := range o.Parents {
				if i > 0 {
					sb.WriteString(", ")
				}
				sb.WriteString("@")
				sb.WriteString(p)
			}
		}
		sb.WriteString("\n")

		names := make([]string, 0, len(o.Fields))
		for name := range o.Fields {
			names = append(names, name)
		}
		sort.Strings(names)

		if len(names) == 0 {
			continue
		}
		for _, name := range names {
			writeValue(&sb, o.Fields[name], name)
		}
	}

	// Top-level `=>` functions, in name order. They form their own namespace and
	// are shown after the objects so the dump is complete.
	fnNames := make([]string, 0, len(s.FunctionMap))
	for name := range s.FunctionMap {
		fnNames = append(fnNames, name)
	}
	sort.Strings(fnNames)
	for _, name := range fnNames {
		fn := s.FunctionMap[name]
		sb.WriteString("\nfunction ")
		sb.WriteString(name)
		sb.WriteString(": ")
		sb.WriteString(fn.Fn.Params)
		sb.WriteString(" => ")
		sb.WriteString(cleanMultiline(fn.Fn.Body))
		sb.WriteString("\n")
	}

	// Named constants, in name order, rendered after the functions.
	constNames := make([]string, 0, len(s.ConstantMap))
	for name := range s.ConstantMap {
		constNames = append(constNames, name)
	}
	sort.Strings(constNames)
	for _, name := range constNames {
		sb.WriteString("\nconst ")
		sb.WriteString(name)
		sb.WriteString(" = ")
		writeInline(&sb, s.ConstantMap[name])
		sb.WriteString("\n")
	}
	return sb.String()
}

// writeValue prints a single field line `.name: <value>` (or a decomposed form
// for complex values).
func writeValue(sb *strings.Builder, v *Value, name string) {
	switch v.Kind {
	case KindNone:
		fmt.Fprintf(sb, "  .%s: none\n", name)
	case KindInt:
		fmt.Fprintf(sb, "  .%s: %d\n", name, v.Int)
	case KindFloat:
		fmt.Fprintf(sb, "  .%s: %g\n", name, v.Float)
	case KindBool:
		fmt.Fprintf(sb, "  .%s: %v\n", name, v.Bool)
	case KindString:
		// Strings are quoted so the presentation is unambiguous and re-parseable.
		fmt.Fprintf(sb, "  .%s: %q\n", name, v.Str)
	case KindRef:
		fmt.Fprintf(sb, "  .%s: @%s\n", name, v.Ref)
	case KindTemplate:
		// Show the reassembled source text (literal parts + {blocks}). The
		// `<template>` tag is a runtime-only construct (the raw file would show
		// the template inline), so it is set apart in angle brackets.
		fmt.Fprintf(sb, "  .%s: <template>\n    %q\n", name, cleanMultiline(v.TemplateString()))
	case KindFunction:
		fmt.Fprintf(sb, "  .%s: %s => %s\n", name, v.Fn.Params, cleanMultiline(v.Fn.Body))
	case KindArray:
		sb.WriteString("  .")
		sb.WriteString(name)
		sb.WriteString(": [")
		for i, e := range v.Array {
			if i > 0 {
				sb.WriteString(", ")
			}
			writeInline(sb, e)
		}
		sb.WriteString("]\n")
	case KindDict:
		sb.WriteString("  .")
		sb.WriteString(name)
		sb.WriteString(": {")
		keys := make([]string, 0, len(v.Dict))
		for k := range v.Dict {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for i, k := range keys {
			if i > 0 {
				sb.WriteString(", ")
			}
			fmt.Fprintf(sb, "%s: ", k)
			writeInline(sb, v.Dict[k])
		}
		sb.WriteString("}\n")
	default:
		fmt.Fprintf(sb, "  .%s: <kind %v>\n", name, v.Kind)
	}
}

// cleanMultiline trims trailing whitespace from each physical line of a
// multi-line block body, so the rendered state (and example-test output) is
// stable and free of editor-trailing-whitespace noise. Lines are otherwise
// preserved verbatim.
func cleanMultiline(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.Join(lines, "\n")
}

// writeInline prints a scalar value without a leading field name or trailing
// newline; used for array/dict elements.
func writeInline(sb *strings.Builder, v *Value) {
	switch v.Kind {
	case KindNone:
		sb.WriteString("none")
	case KindInt:
		fmt.Fprintf(sb, "%d", v.Int)
	case KindFloat:
		fmt.Fprintf(sb, "%g", v.Float)
	case KindBool:
		fmt.Fprintf(sb, "%v", v.Bool)
	case KindString:
		fmt.Fprintf(sb, "%q", v.Str)
	case KindRef:
		fmt.Fprintf(sb, "@%s", v.Ref)
	case KindTemplate:
		fmt.Fprintf(sb, "%q", v.TemplateString())
	case KindFunction:
		fmt.Fprintf(sb, "%s => %s", v.Fn.Params, v.Fn.Body)
	case KindArray:
		sb.WriteString("[")
		for i, e := range v.Array {
			if i > 0 {
				sb.WriteString(", ")
			}
			writeInline(sb, e)
		}
		sb.WriteString("]")
	case KindDict:
		sb.WriteString("{")
		keys := make([]string, 0, len(v.Dict))
		for k := range v.Dict {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for i, k := range keys {
			if i > 0 {
				sb.WriteString(", ")
			}
			fmt.Fprintf(sb, "%s: ", k)
			writeInline(sb, v.Dict[k])
		}
		sb.WriteString("}")
	default:
		fmt.Fprintf(sb, "<kind %v>", v.Kind)
	}
}
