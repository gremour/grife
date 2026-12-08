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

// Marshal encodes the state to GOB bytes. It does no file I/O. The returned
// bytes are self-contained: decoding them with Unmarshal reproduces an
// equivalent state, including the parsed code-layer ASTs.
func Marshal(st *model.State) ([]byte, error) {
	registerAST()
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
	return st, nil
}
