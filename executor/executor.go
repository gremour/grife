// Package executor analyses and runs a single player command.
//
// It is the glue between the user and the interpreter: given a game state and a
// command line, it resolves the command's verb and subject(s), calls the verb's
// `do` function and reports the result, the debug output and any error back to
// the caller. The executor owns no presentation and no game loop — that is the
// player's (an executable such as `cmd/congrife`) job: the player reads a line,
// hands it to Step, and routes Step's result to the user.
package executor

import (
	"fmt"
	"strings"

	"github.com/gremour/grife/interpreter"
	"github.com/gremour/grife/model"
)

// Validate checks that st is a playable game state. It verifies that the state
// defines the __player object and that its `location` is not `none` but a
// reference to an existing object (the starting room). This is the executor's
// contract on the state — the parser itself stays game-agnostic. The player
// calls it once on startup (for a released GOB) before entering the loop.
func Validate(st *model.State) error {
	obj := st.Get("__player")
	if obj == nil {
		return fmt.Errorf("game state has no __player object; declare '__player:' with a '.location' pointing at the starting room")
	}
	v, ok := st.Lookup(obj, "location")
	if !ok || v == nil {
		return fmt.Errorf("__player has no .location field; set '.location: @<room>' to the starting room")
	}
	if v.Kind == model.KindNone {
		return fmt.Errorf("__player.location is 'none'; set it to the starting room, e.g. '.location: @kitchen'")
	}
	if v.Kind != model.KindRef {
		return fmt.Errorf("__player.location must be a reference to an object, got %s", v.Kind)
	}
	if st.Get(v.Ref) == nil {
		return fmt.Errorf("__player.location references unknown object %q", v.Ref)
	}
	return nil
}

// Result reports the outcome of one command line or of game startup.
type Result struct {
	Text  string   // the text to show on stdout: the verb's result text.
	Debug []string // debug() output collected from the executed grife code.
	Err   error    // a command-level error to print on stderr: unknown verb,
	// unknown subject, a verb without a working `do`, or a runtime error. When
	// Err is non-nil, Text is empty.
	Exit bool // the command was the special "exit" command.
}

// Start reports what a game should show when it begins: the value of the
// `__intro` verb's `do` (a welcome text) followed by the `__look` verb's `do`
// (the starting location's description). Both are optional — a missing one is
// skipped. It is called by the player once, before the command loop.
func Start(st *model.State) *Result {
	if err := Validate(st); err != nil {
		return &Result{Err: err}
	}
	var parts []string
	var dbg []string
	for _, id := range []string{"__intro", "__look"} {
		o := st.Get(id)
		if o == nil {
			continue
		}
		text, d, err := runDo(st, o)
		dbg = append(dbg, d...)
		if err != nil {
			return &Result{Debug: dbg, Err: err}
		}
		if text != "" {
			parts = append(parts, text)
		}
	}
	return &Result{Text: strings.Join(parts, "\n"), Debug: dbg}
}

// Step parses and executes one command line against st. It resolves the verb
// ("unknown verb: <word>" when none matches), resolves each subject object by
// name ("there's no <word> here" when one is missing), then calls the verb's
// `do` function with those objects and renders its result.
//
// Resolution and run-time problems are reported through Result.Err (which the
// player prints to stderr) rather than a Go-level fatal error, so the player's
// loop can continue after a bad command.
func Step(st *model.State, line string) *Result {
	if err := Validate(st); err != nil {
		return &Result{Err: err}
	}
	if strings.TrimSpace(line) == "" {
		return &Result{}
	}
	words := strings.Fields(line)
	if words[0] == "exit" {
		return &Result{Exit: true}
	}

	verb := findVerb(st, words[0])
	if verb == nil {
		return &Result{Err: fmt.Errorf("unknown verb: %s", words[0])}
	}

	// The remaining words are the command's subjects; each must name an object.
	// They are bound left to right to the verb's `do` parameters. (The copulative
	// conjunction "и" and grammatical cases are not handled yet.)
	args := make([]*model.Value, 0, len(words)-1)
	for _, w := range words[1:] {
		obj := findObjectByName(st, w)
		if obj == nil {
			return &Result{Err: fmt.Errorf("there's no %s here", w)}
		}
		args = append(args, model.NewRef(obj.ID))
	}

	do, ok := st.Lookup(verb, "do")
	if !ok {
		return &Result{Err: fmt.Errorf("verb has no 'do': %s", words[0])}
	}
	// A `.do` that holds a plain string is a static response: return it directly
	// with no interpretation. (Declarative `=>` functions are the general route.)
	if do.Kind == model.KindString {
		return &Result{Text: do.Str}
	}
	if do.Kind != model.KindFunction {
		return &Result{Err: fmt.Errorf("verb 'do' must be a function or a string: %s", words[0])}
	}
	if do.Fn.BodyAst == nil {
		return &Result{Err: fmt.Errorf("verb 'do' function body not parsed: %s", words[0])}
	}

	// Run the verb's `do` function through the existing interpreter boundary. The
	// field value already carries the parsed body (BodyAst) and parameter list
	// (Params); base is the verb object, lazy=false so a `do` may mutate state
	// (e.g. move_player writes __player.location).
	val, dbg, err := interpreter.EvaluateArgs(st, verb, do.Fn.BodyAst, do.Fn.Params, args, false)
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	if val == nil {
		return &Result{Debug: dbg}
	}
	text, err := interpreter.ToString(val)
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	return &Result{Text: text, Debug: dbg}
}

// runDo invokes an object's `do` function with no arguments and renders its
// result text. It is used by Start to evaluate the optional `__intro`/`__look`
// startup verbs. A nil or non-callable `do` yields an error (the object is
// expected to be a verb).
func runDo(st *model.State, obj *model.Object) (string, []string, error) {
	do, ok := st.Lookup(obj, "do")
	if !ok {
		return "", nil, fmt.Errorf("object %s has no 'do'", obj.ID)
	}
	// A `.do` that holds a plain string is a static response.
	if do.Kind == model.KindString {
		return do.Str, nil, nil
	}
	if do.Kind != model.KindFunction {
		return "", nil, fmt.Errorf("object %s 'do' must be a function or a string", obj.ID)
	}
	if do.Fn.BodyAst == nil {
		return "", nil, fmt.Errorf("object %s 'do' function body not parsed", obj.ID)
	}
	val, dbg, err := interpreter.EvaluateArgs(st, obj, do.Fn.BodyAst, do.Fn.Params, nil, false)
	if err != nil {
		return "", dbg, err
	}
	text, err := interpreter.ToString(val)
	return text, dbg, err
}

// findVerb returns the first object that inherits (transitively) from __verb and
// whose `name` matches word, or nil if no such verb exists.
func findVerb(st *model.State, word string) *model.Object {
	for _, o := range st.Objects() {
		if !isDescendant(st, o, "__verb") {
			continue
		}
		if objectNamed(st, o, word) {
			return o
		}
	}
	return nil
}

// findObjectByName returns the first object in the state whose `name` matches
// word, or nil if none does.
func findObjectByName(st *model.State, word string) *model.Object {
	for _, o := range st.Objects() {
		if objectNamed(st, o, word) {
			return o
		}
	}
	return nil
}

// objectNamed reports whether o's `name` field equals word.
func objectNamed(st *model.State, o *model.Object, word string) bool {
	v, ok := st.Lookup(o, "name")
	return ok && v.Kind == model.KindString && v.Str == word
}

// isDescendant reports whether o inherits from ancestorID, either directly or
// transitively through its parent chain (leftmost parent first).
func isDescendant(st *model.State, o *model.Object, ancestorID string) bool {
	for _, p := range o.Parents {
		if p == ancestorID {
			return true
		}
		if parent := st.Get(p); parent != nil && isDescendant(st, parent, ancestorID) {
			return true
		}
	}
	return false
}
