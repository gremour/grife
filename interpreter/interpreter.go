// Package interpreter evaluates the parsed grife code layer.
//
// A snippet `{ ... }` or a `=>` function body is a lazily-parsed, lazily
// evaluated value. This package walks the AST that the code-layer parse pass
// stored in Model.Snippet.Ast / Model.Function.BodyAst and produces the
// resulting value, driving the interpreter's single documented boundary:
//
//   - runtime errors are reported one at a time (the engine stops on the first),
//   - `debug(...)` messages are collected as a []string, and `print(...)` /
//     bare-string statements are collected as a separate []string of output,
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
// messages, all printed output lines (`print(...)` and bare-string statements),
// and the first runtime error (nil on success). Lazy templates must not write
// to the state; pass lazy=true for them.
func Evaluate(st *model.State, base *model.Object, prog *model.Program, lazy bool) (*model.Value, []string, []string, error) {
	return EvaluateArgs(st, base, prog, "", nil, lazy)
}

// EvaluateArgs is Evaluate with a set of arguments bound to the function's
// parameters (for `=>` functions). params is the raw parameter list text (a
// comma-separated string); when nil, no parameters are bound.
func EvaluateArgs(st *model.State, base *model.Object, prog *model.Program, params string, args []*model.Value, lazy bool) (*model.Value, []string, []string, error) {
	v, dbg, prt, _, _, err := evaluate(st, base, prog, params, args, lazy, nil)
	return v, dbg, prt, err
}

// EvaluateRun is EvaluateArgs with a report of whether the program requested the
// game to end (the `exit` builtin was called) and whether it requested to roll
// back the last turn (the `undo` builtin was called). The executor uses these
// out-of-band flags to act after a verb's `do` completes; grife code consumes
// the builtins' return values directly. EvaluateArgs/Evaluate drop both flags.
func EvaluateRun(st *model.State, base *model.Object, prog *model.Program, params string, args []*model.Value, lazy bool) (*model.Value, []string, []string, bool, bool, error) {
	return evaluate(st, base, prog, params, args, lazy, nil)
}

// EvaluateMethod is EvaluateRun with a method context, so a `super()` call
// inside the body re-dispatches the same method name on the receiver's
// ancestors. recv is the object `.` resolves against and on whose parent chain
// `super()` searches; name is the method's field name. The executor invokes
// the `game` hooks and verbs through this entry so their overrides can call
// `super()` instead of copying the base code.
func EvaluateMethod(st *model.State, recv *model.Object, prog *model.Program, params string, args []*model.Value, lazy bool, name string) (*model.Value, []string, []string, bool, bool, error) {
	return evaluate(st, recv, prog, params, args, lazy, []superFrame{{
		name:  name,
		recv:  recv,
		where: recv,
		args:  args,
	}})
}

// evaluate is the shared evaluation core. It returns the snippet value, the
// debug and print buffers, whether `exit()` was requested, whether `undo()` was
// requested, and the first error.
func evaluate(st *model.State, base *model.Object, prog *model.Program, params string, args []*model.Value, lazy bool, supers []superFrame) (*model.Value, []string, []string, bool, bool, error) {
	rt := &runtime{
		st:     st,
		dbg:    make([]string, 0),
		prt:    make([]string, 0),
		lazy:   lazy,
		supers: supers,
	}
	if prog != nil {
		rt.path = prog.Path
	}
	env := newEnv(nil)
	if params != "" {
		names := splitParams(params)
		if len(args) > len(names) {
			return nil, rt.dbg, rt.prt, rt.exited, rt.undo, rt.errorf(model.Pos{}, "too many arguments: expected %d, got %d", len(names), len(args))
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
	v, _, err := rt.evalStmts(prog.Body, env)
	if err != nil {
		if fe, ok := err.(*flowErr); ok {
			switch fe.sig {
			case sigReturn:
				// `return` reached the top of the evaluation, which only happens
				// if the body is a function body; its value is the result.
				// A logic error signalled via error() still takes precedence.
				if rt.logicErr != nil {
					return nil, rt.dbg, rt.prt, rt.exited, rt.undo, rt.logicErr
				}
				return fe.val, rt.dbg, rt.prt, rt.exited, rt.undo, nil
			default:
				return nil, rt.dbg, rt.prt, rt.exited, rt.undo, rt.errorf(model.Pos{}, "break/continue outside a loop")
			}
		}
		return nil, rt.dbg, rt.prt, rt.exited, rt.undo, err
	}
	if rt.logicErr != nil {
		return nil, rt.dbg, rt.prt, rt.exited, rt.undo, rt.logicErr
	}
	return v, rt.dbg, rt.prt, rt.exited, rt.undo, nil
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
	st       *model.State
	base     *model.Object
	dbg      []string
	prt      []string
	lazy     bool
	path     string       // owner snippet/function path (kitchen.desc) labeling errors.
	exited   bool         // set when the `exit` builtin requests the game to end.
	undo     bool         // set when the `undo` builtin requests rolling back the last turn.
	logicErr error        // set by the `error` builtin: the first logic error signalled in this run.
	supers   []superFrame // the stack of enclosing method calls, for `super()`.
}

// superFrame records one method call currently being executed, so that a
// `super()` inside its body can re-dispatch the same method name one step up
// the inheritance chain. recv is the object `.` resolves against (the receiver
// of the method call); where is the object whose ancestor chain `super()`
// should search next (the object that actually carries the currently-running
// override); args are the arguments the method was originally called with,
// which a bare `super()` forwards to the base. noShadow marks a frame created
// to run a captured override shadow (see runSuper): its body's own `super()`
// must not re-dispatch the same shadow, or it would recurse — it falls through
// to the ancestor walk instead.
type superFrame struct {
	name     string
	recv     *model.Object
	where    *model.Object
	args     []*model.Value
	noShadow bool
}

// errorf records the first error, formatting a message with the position and,
// when one is known, the owning snippet/function path. Only the first error is
// kept (the engine stops on it). Besides the flat one-line `msg` (returned as-is
// by Error), it stores the bare cause and the owner-path trace separately so the
// player can re-render the error Rust-style (see model.RenderError).
func (rt *runtime) errorf(pos model.Pos, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	flat := msg
	if pos.File != "" || pos.Line != 0 {
		flat = fmt.Sprintf("%s:%d:%d: %s", pos.File, pos.Line, pos.Col, flat)
	}
	if rt.path != "" {
		flat = rt.path + ": " + flat
	}
	return &rtError{pos: pos, msg: flat, path: rt.path, cause: msg, trace: rt.path}
}

// rtError is a runtime error discovered while evaluating the code layer. `msg`
// is the flat one-line string (owner trace + position + cause) that Error()
// returns; `cause` and `trace` plus `pos` let a caller rebuild it Rust-style.
type rtError struct {
	pos   model.Pos
	msg   string
	path  string
	cause string // the bare cause message, without position or owner path.
	trace string // owner-path call trace, `outer -> inner` ("" when unknown).
}

func (e *rtError) Error() string { return e.msg }

// Position reports the error's source position (zero when unknown).
func (e *rtError) Position() model.Pos { return e.pos }

// Header is the one-line message for a Rust-style diagnostic: the owner-path
// trace plus the bare cause, without the position (the position lives on the
// arrow line of the rendered source block). It satisfies model.PositionedError.
func (e *rtError) Header() string {
	if e.trace != "" {
		return e.trace + ": " + e.cause
	}
	return e.cause
}
