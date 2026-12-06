// Package interpreter evaluates the parsed grife code layer.
//
// A snippet `{ ... }` or a `=>` function body is a lazily-parsed, lazily
// evaluated value. This package walks the AST that the code-layer parse pass
// stored in Model.Snippet.Ast / Model.Function.BodyAst and produces the
// resulting value, driving the interpreter's single documented boundary:
//
//   - runtime errors are reported one at a time (the engine stops on the first),
//   - `debug(...)` messages are collected as a []string,
//   - explicit `=>` functions may mutate the state, lazy templates may not.
//
// There is no persistent Interpreter object: evaluation is a pure function of
// the state (which it may mutate), a base object, a Program and an argument
// list.
package interpreter

import (
	"fmt"

	"github.com/gremour/grife/model"
)

// Evaluate runs a parsed snippet body against st with base as the object in
// whose field the snippet appears. It returns the snippet's value, all debug
// messages emitted during evaluation, and the first runtime error (nil on
// success). Lazy templates must not write to the state; pass lazy=true for
// them.
func Evaluate(st *model.State, base *model.Object, prog *model.Program, lazy bool) (*model.Value, []string, error) {
	return EvaluateArgs(st, base, prog, "", nil, lazy)
}

// EvaluateArgs is Evaluate with a set of arguments bound to the function's
// parameters (for `=>` functions). params is the raw parameter list text (a
// comma-separated string); when nil, no parameters are bound.
func EvaluateArgs(st *model.State, base *model.Object, prog *model.Program, params string, args []*model.Value, lazy bool) (*model.Value, []string, error) {
	rt := &runtime{
		st:    st,
		dbg:   make([]string, 0),
		lazy:  lazy,
		stack: make([]string, 0, 4),
	}
	if prog != nil {
		rt.path = prog.Path
	}
	env := newEnv(nil)
	if params != "" {
		names := splitParams(params)
		if len(args) > len(names) {
			return nil, rt.dbg, rt.errorf(model.Pos{}, "too many arguments: expected %d, got %d", len(names), len(args))
		}
		for i, name := range names {
			if i < len(args) {
				env.def(name, args[i])
			} else {
				env.def(name, model.NewValueNone())
			}
		}
	}
	if base != nil {
		rt.base = base
	}
	v, err := rt.evalStmts(prog.Body, env)
	if err != nil {
		if fe, ok := err.(*flowErr); ok {
			switch fe.sig {
			case sigReturn:
				// `return` reached the top of the evaluation, which only happens
				// if the body is a function body; its value is the result.
				return fe.val, rt.dbg, nil
			default:
				return nil, rt.dbg, rt.errorf(model.Pos{}, "break/continue outside a loop")
			}
		}
		return nil, rt.dbg, err
	}
	return v, rt.dbg, nil
}

func splitParams(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			out = append(out, trim(s[start:i]))
			start = i + 1
		}
	}
	out = append(out, trim(s[start:]))
	return out
}

func trim(s string) string {
	i, j := 0, len(s)
	for i < j && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n') {
		i++
	}
	for j > i && (s[j-1] == ' ' || s[j-1] == '\t' || s[j-1] == '\n') {
		j--
	}
	return s[i:j]
}

// env is a lexical scope chain for code-local variables. `:` declarations and
// function parameters create bindings; lookups walk up the chain.
type env struct {
	vars   map[string]*model.Value
	parent *env
}

func newEnv(parent *env) *env {
	return &env{vars: make(map[string]*model.Value), parent: parent}
}

func (e *env) def(name string, v *model.Value) { e.vars[name] = v }

func (e *env) lookup(name string) (*model.Value, bool) {
	for s := e; s != nil; s = s.parent {
		if v, ok := s.vars[name]; ok {
			return v, true
		}
	}
	return nil, false
}

// runtime carries everything evaluation needs that is not part of the AST.
type runtime struct {
	st    *model.State
	base  *model.Object
	dbg   []string
	lazy  bool
	path  string   // owner snippet/function path (kitchen.desc) labeling errors.
	stack []string // function-call chain for message rendering
}

// errorf records the first error, formatting a message with the position and,
// when one is known, the owning snippet/function path. Only the first error is
// kept (the engine stops on it).
func (rt *runtime) errorf(pos model.Pos, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	if pos.File != "" || pos.Line != 0 {
		msg = fmt.Sprintf("%s:%d:%d: %s", pos.File, pos.Line, pos.Col, msg)
	}
	if rt.path != "" {
		msg = rt.path + ": " + msg
	}
	return &rtError{pos: pos, msg: msg, path: rt.path}
}

// rtError is a runtime error discovered while evaluating the code layer.
type rtError struct {
	pos  model.Pos
	msg  string
	path string
}

func (e *rtError) Error() string { return e.msg }
