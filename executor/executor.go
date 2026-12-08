// Package executor analyses and runs the player's commands.
//
// It is the glue between the user and the interpreter: given a game state and a
// way to read command lines, it runs the game loop, resolves each command's verb
// and subject(s), calls the verb's `do` function and hands the resulting text to
// the caller for display. The executor owns no presentation (that is the
// player's job): it only decides what text each command should show.
package executor

import (
	"fmt"
	"strings"

	"github.com/gremour/grife/interpreter"
	"github.com/gremour/grife/model"
)

// Input is a source of player command lines. Each call returns the next line and
// ok=true, or ok=false when the input is exhausted (end of input / file).
type Input func() (line string, ok bool)

// Output receives the text a command produces for the player.
type Output func(text string)

// Run drives the game loop until the special "exit" command or the end of
// input. Each line read from in is executed and its resulting text delivered to
// out. After the "exit" command (or end of input) Run returns.
//
// The player contract is validated first: if st does not contain a playable
// __player (see Validate), the diagnostic is delivered to out and Run returns
// without reading any input.
func Run(st *model.State, in Input, out Output) {
	if err := Validate(st); err != nil {
		if out != nil {
			out(err.Error())
		}
		return
	}
	for {
		line, ok := in()
		if !ok {
			return
		}
		res := Step(st, line)
		if res.Text != "" {
			out(res.Text)
		}
		if res.Exit {
			return
		}
	}
}

// Validate checks that st is a playable game state. It verifies that the state
// defines the __player object and that its `location` is not `none` but a
// reference to an existing object (the starting room). This is the executor's
// contract on the state — the parser itself stays game-agnostic.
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

// Result reports the outcome of one command line.
type Result struct {
	Text  string   // the text to show the player (verb result or a diagnostic line).
	Debug []string // debug() output collected from the executed grife code.
	Exit  bool     // the command was the special "exit" command.
}

// Step parses and executes one command line against st. It resolves the verb
// ("unknown verb: <word>" when none matches), resolves each subject object by
// name ("there's no <word> here" when one is missing), then calls the verb's
// `do` function with those objects and renders its result.
//
// Resolution and run-time problems are user-facing, so they are reported through
// Result.Text rather than a Go error; the caller prints them and continues.
func Step(st *model.State, line string) *Result {
	if err := Validate(st); err != nil {
		return &Result{Text: err.Error()}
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
		return &Result{Text: "unknown verb: " + words[0]}
	}

	// The remaining words are the command's subjects; each must name an object.
	// They are bound left to right to the verb's `do` parameters. (The copulative
	// conjunction "и" and grammatical cases are not handled yet.)
	args := make([]*model.Value, 0, len(words)-1)
	for _, w := range words[1:] {
		obj := findObjectByName(st, w)
		if obj == nil {
			return &Result{Text: "there's no " + w + " here"}
		}
		args = append(args, model.NewRef(obj.ID))
	}

	do, ok := st.Lookup(verb, "do")
	if !ok || do.Kind != model.KindFunction {
		return &Result{Text: "verb has no 'do' function: " + words[0]}
	}
	if do.Fn.BodyAst == nil {
		return &Result{Text: "verb 'do' function body not parsed: " + words[0]}
	}

	// Run the verb's `do` function through the existing interpreter boundary. The
	// field value already carries the parsed body (BodyAst) and parameter list
	// (Params); base is the verb object, lazy=false so a `do` may mutate state
	// (e.g. move_player writes __player.location).
	val, dbg, err := interpreter.EvaluateArgs(st, verb, do.Fn.BodyAst, do.Fn.Params, args, false)
	if err != nil {
		return &Result{Text: err.Error(), Debug: dbg}
	}
	if val == nil {
		return &Result{Debug: dbg}
	}
	text, err := interpreter.ToString(val)
	if err != nil {
		return &Result{Text: err.Error(), Debug: dbg}
	}
	return &Result{Text: text, Debug: dbg}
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
