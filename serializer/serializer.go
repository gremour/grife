// Package serializer converts a game State to/from GOB bytes.
//
// It deliberately does no file I/O: the caller decides where the bytes go. A
// released game (built by the `grifec` tool) and a saved game both land here.
//
// GOB is used directly on the State: its object/function maps are exported (see
// model.State.ObjectMap / FunctionMap), so no mirror DTO is needed. The parsed
// code-layer ASTs (interpolated strings, snippets, `=>` bodies) live in
// interface-typed fields, so every concrete Expr/Stmt node type is registered
// with gob for encoding behind an interface.
package serializer

import (
	"bytes"
	"encoding/gob"
	"sync"

	"github.com/gremour/grife/model"
)

var registerOnce sync.Once

// registerAST registers every concrete code-layer AST node type with gob, so it
// can be encoded where it appears behind the Expr/Stmt interfaces (program
// bodies, interpolation parts, function bodies). It is idempotent.
//
// This list is mandatory and must be kept in sync with model: gob cannot encode
// a value whose concrete type is hidden behind an interface unless that type is
// registered here first (encoding fails with "gob: type not registered for
// interface"). Whenever a new Expr/Stmt node type is added to model/ast.go,
// register it here too + add a round-trip case in serializer_test.go.
func registerAST() {
	registerOnce.Do(func() {
		// Expressions.
		gob.Register(&model.IntLit{})
		gob.Register(&model.FloatLit{})
		gob.Register(&model.StrLit{})
		gob.Register(&model.StrInterp{})
		gob.Register(&model.ArrayLit{})
		gob.Register(&model.BoolLit{})
		gob.Register(&model.NoneLit{})
		gob.Register(&model.ObjectLit{})
		gob.Register(&model.Ident{})
		gob.Register(&model.FieldRef{})
		gob.Register(&model.DotSelf{})
		gob.Register(&model.Select{})
		gob.Register(&model.Unary{})
		gob.Register(&model.Binary{})
		gob.Register(&model.Ternary{})
		gob.Register(&model.Call{})
		gob.Register(&model.Index{})
		// Statements.
		gob.Register(&model.ExprStmt{})
		gob.Register(&model.BlockStmt{})
		gob.Register(&model.If{})
		gob.Register(&model.ForIn{})
		gob.Register(&model.ForCond{})
		gob.Register(&model.Break{})
		gob.Register(&model.Continue{})
		gob.Register(&model.Return{})
		gob.Register(&model.Assign{})
	})
}

// Marshal encodes the full state to GOB bytes, including the live-session turn
// history (the undo() snapshot stack), so saving and reloading a session
// preserves what can still be undone. It does no file I/O. The returned bytes are
// self-contained: decoding them with Unmarshal reproduces an equivalent state,
// including the parsed code-layer ASTs and the turn history.
func Marshal(st *model.State) ([]byte, error) {
	return marshal(st, true)
}

// MarshalSnapshot encodes the state to GOB bytes WITHOUT the turn history. It is
// what SnapshotTurn uses to record an undo pre-image: each pre-image must be the
// plain game state with no trace of the growing undo stack, or the stack would
// carry its past snapshots back in time and bloat quadratically as it grows.
func MarshalSnapshot(st *model.State) ([]byte, error) {
	return marshal(st, false)
}

// marshal is the shared encoding core. includeHistory=false drops the state's
// History field from the wire, so an undo pre-image never embeds the stack that
// already holds earlier pre-images. In both cases Marshal is a no-op on st: the
// cyclic Base back-references and (when excluded) the history are restored
// before returning, on success and on error alike.
func marshal(st *model.State, includeHistory bool) ([]byte, error) {
	registerAST()
	// Every declarative template field carries a Base pointer back to its
	// declaring object, which would make the object graph cyclic (and
	// ungob-able). We snapshot those pointers, nil them for the wire, and
	// restore them afterwards so Marshal is a no-op on st.
	bases := snapshotBases(st)
	clearBases(st)
	defer restoreBases(bases)
	var hist *model.TurnHistory
	if !includeHistory {
		hist = st.History
		st.History = nil
		defer func() { st.History = hist }()
	}
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	if err := enc.Encode(st); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Unmarshal decodes GOB bytes produced by Marshal back into a State. It does no
// file I/O. It does not validate the state; validation (e.g. that a released
// game is playable) is the caller's concern (see the executor package).
func Unmarshal(data []byte) (*model.State, error) {
	registerAST()
	st := model.NewState()
	dec := gob.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(st); err != nil {
		return nil, err
	}
	// The decoded state has no Base pointers (they were dropped on the wire):
	// restore each template's owner from the object that declares its field,
	// exactly as the parser stamped them at load time.
	for _, o := range st.Objects() {
		for _, v := range o.Fields {
			stampBase(v, o)
		}
		for _, v := range o.Shadow {
			stampBase(v, o)
		}
	}
	return st, nil
}

// baseRef records a template value and the owner its Base must point at, so the
// cyclic Base back-reference can be dropped for gob and restored afterwards.
type baseRef struct {
	v    *model.Value
	base *model.Object
}

// snapshotBases collects every KindTemplate value reachable from the state's
// objects together with its current Base owner.
func snapshotBases(st *model.State) []baseRef {
	var out []baseRef
	var rec func(v *model.Value)
	rec = func(v *model.Value) {
		switch v.Kind {
		case model.KindTemplate:
			out = append(out, baseRef{v: v, base: v.Base})
		case model.KindArray:
			for _, e := range v.Array {
				rec(e)
			}
		case model.KindDict:
			for _, e := range v.Dict {
				rec(e)
			}
		}
	}
	for _, o := range st.Objects() {
		for _, v := range o.Fields {
			rec(v)
		}
		for _, v := range o.Shadow {
			rec(v)
		}
	}
	return out
}

// restoreBases re-attaches each recorded Base owner, undoing clearBases.
func restoreBases(refs []baseRef) {
	for _, r := range refs {
		r.v.Base = r.base
	}
}

// clearBases nils the Base owner on every KindTemplate value reachable from the
// state's objects, breaking the cycle that would otherwise overflow gob.
func clearBases(st *model.State) {
	for _, o := range st.Objects() {
		for _, v := range o.Fields {
			clearValueBase(v)
		}
		for _, v := range o.Shadow {
			clearValueBase(v)
		}
	}
}

func clearValueBase(v *model.Value) {
	switch v.Kind {
	case model.KindTemplate:
		v.Base = nil
	case model.KindArray:
		for _, e := range v.Array {
			clearValueBase(e)
		}
	case model.KindDict:
		for _, e := range v.Dict {
			clearValueBase(e)
		}
	}
}

// stampBase records the owning object on every KindTemplate reached through a
// field value, so a template's bare `.` resolves against its owner even after
// the value is copied (e.g. clone'd into a dict). It mirrors the parser's
// stampBase and is used by Unmarshal to rebuild the Base pointers that were
// dropped on the wire.
func stampBase(v *model.Value, owner *model.Object) {
	switch v.Kind {
	case model.KindTemplate:
		if v.Base == nil {
			v.Base = owner
		}
	case model.KindArray:
		for _, e := range v.Array {
			stampBase(e, owner)
		}
	case model.KindDict:
		for _, e := range v.Dict {
			stampBase(e, owner)
		}
	}
}
