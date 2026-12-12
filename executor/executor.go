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
	Err   error    // a command-level error to print: a verb with no working `do`,
	// a runtime error, or an unknown verb/subject that the game's
	// unknown_verb/unknown_noun hooks did not answer. When Err is non-nil, Text
	// is empty.
	// Exit is set when the executed verb's code called the `exit` builtin: the
	// player should end the game after this turn.
	Exit bool
}

// Start reports what a game should show when it begins: the value of the
// game's `__game.on_start` hook. The hook is written in grife and is the single
// point through which a game composes its startup output — e.g. it calls
// `__intro.do()` for the welcome (the resulting string is printed automatically)
// and returns `__look.do()` for the starting location's description. The executor hard-codes no `__intro`/`__look`
// startup verbs, so a game is free to welcome the player however it likes. A
// missing `__game` object or `on_start` field is a silent no-op. It is called by
// the player once, before the command loop.
func Start(st *model.State) *Result {
	if err := Validate(st); err != nil {
		return &Result{Err: err}
	}
	text, dbg, err := runHook(st, "on_start")
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	return &Result{Text: text, Debug: dbg}
}

// Step parses and executes one command line against st. It resolves the verb
// (calling the `__game.unknown_verb` hook when none matches, so a game phrases
// its own message), resolves each subject object by name (calling
// `__game.unknown_noun` when one is missing), then calls the verb's `do` function
// with those objects and renders its result. The two hooks fall back to the
// executor's default errors when a game has no `__game`/hook.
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

	verb := findVerb(st, words[0])
	if verb == nil {
		return fallbackHook(st, "unknown_verb", words[0], fmt.Errorf("unknown verb: %s", words[0]))
	}

	// The remaining words are the command's subjects; each must name an object.
	// They are bound left to right to the verb's `do` parameters. (The copulative
	// conjunction "и" and grammatical cases are not handled yet.)
	args := make([]*model.Value, 0, len(words)-1)
	for _, w := range words[1:] {
		obj := findObjectByName(st, w)
		if obj == nil {
			return fallbackHook(st, "unknown_noun", w, fmt.Errorf("there's no %s here", w))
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
	// (e.g. move_player writes __player.location). It runs as method "do" on the
	// verb, so an overridden verb can call `super()` to reuse its ancestor's body.
	val, dbg, prt, exited, err := interpreter.EvaluateMethod(st, verb, do.Fn.BodyAst, do.Fn.Params, args, false, "do")
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	// The verb's code called the `exit` builtin: the game ends after this turn.
	if exited {
		return &Result{Exit: true, Debug: dbg}
	}
	if val == nil {
		return &Result{Text: strings.Join(prt, "\n"), Debug: dbg}
	}
	text, err := interpreter.ToString(val)
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	return &Result{Text: prependText(text, prt), Debug: dbg}
}

// evalField evaluates a field value that is either a plain string (rendered
// verbatim) or a `=>` function (called with the given args) on the given base
// object, and renders its result text. `name` is used only for error messages.
func evalField(st *model.State, base *model.Object, name string, v *model.Value, args []*model.Value) (string, []string, error) {
	if v.Kind == model.KindString {
		return v.Str, nil, nil
	}
	if v.Kind != model.KindFunction {
		return "", nil, fmt.Errorf("object %s '%s' must be a function or a string", base.ID, name)
	}
	if v.Fn.BodyAst == nil {
		return "", nil, fmt.Errorf("object %s '%s' function body not parsed", base.ID, name)
	}
	val, dbg, prt, _, err := interpreter.EvaluateMethod(st, base, v.Fn.BodyAst, v.Fn.Params, args, false, name)
	if err != nil {
		return "", dbg, err
	}
	// A hook that returns `none` produced no output text (e.g. one that only
	// calls debug(...)); render nothing rather than the string "none".
	if val == nil || val.Kind == model.KindNone {
		return strings.Join(prt, "\n"), dbg, nil
	}
	text, err := interpreter.ToString(val)
	if err != nil {
		return "", dbg, err
	}
	return prependText(text, prt), dbg, err
}

// prependText returns printed-output lines joined and placed in front of text,
// separated by a newline when both are present. print()/bare-string output
// always precedes the command's result text.
func prependText(text string, prt []string) string {
	if len(prt) == 0 {
		return text
	}
	head := strings.Join(prt, "\n")
	if text == "" {
		return head
	}
	return head + "\n" + text
}

// runHook evaluates the optional lifecycle hook `field` on the game's root
// object (e.g. on_start, before_turn, after_turn). The root is the author's
// inheritor of the stdlib `__game` (see GameObject), so overrides take effect
// and relative field reads such as `.title` resolve against it. Hooks are
// optional: a missing root object or a missing field is a silent no-op (empty
// text, no error); a present field is evaluated like a verb's `do`, with args
// (if any) bound to the hook function's parameters.
func runHook(st *model.State, field string, args ...*model.Value) (string, []string, error) {
	game := GameObject(st)
	if game == nil {
		return "", nil, nil
	}
	v, ok := st.Lookup(game, field)
	if !ok {
		return "", nil, nil
	}
	return evalField(st, game, field, v, args)
}

// fallbackHook runs an optional `__game` fallback hook (unknown_verb for an
// unresolved verb, unknown_noun for an unresolved subject) with the unresolved
// word bound to the hook's parameter, so a game phrases its own "I don't
// understand" message instead of the executor's. When the hook is missing on
// the game's root (raw states, older games) or yields no text, def is returned
// so a bad command is still reported rather than silently swallowed.
func fallbackHook(st *model.State, field, word string, def error) *Result {
	text, dbg, err := runHook(st, field, model.NewString(word))
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	if text == "" {
		return &Result{Debug: dbg, Err: def}
	}
	return &Result{Text: text, Debug: dbg}
}

// BeforeTurn runs the game's optional `__game.before_turn` hook, if any. It is
// called by the player once before each real (non-blank) turn. The resolved
// verb object (or nil when the command has no matching verb) is passed to the
// hook as its `verb` parameter.
func BeforeTurn(st *model.State, verb *model.Object) *Result {
	text, dbg, err := runHook(st, "before_turn", verbArg(verb))
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	return &Result{Text: text, Debug: dbg}
}

// AfterTurn runs the game's optional `__game.after_turn` hook, if any. It is
// called by the player after each real (non-blank) turn. The resolved verb
// object (or nil when the command has no matching verb) is passed to the hook
// as its `verb` parameter.
func AfterTurn(st *model.State, verb *model.Object) *Result {
	text, dbg, err := runHook(st, "after_turn", verbArg(verb))
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	return &Result{Text: text, Debug: dbg}
}

// verbArg builds the hook argument value for the resolved verb: a reference to
// the verb object, or `none` when there is no verb.
func verbArg(v *model.Object) *model.Value {
	if v == nil {
		return model.NewValueNone()
	}
	return model.NewRef(v.ID)
}

// ResolveVerb returns the verb object (a descendant of `__verb`) whose `name`
// matches word, or nil when no verb matches.
func ResolveVerb(st *model.State, word string) *model.Object {
	return findVerb(st, word)
}

// findVerb returns the first object that inherits (transitively) from __verb and
// whose `name` — or one of its `syn` synonyms — matches word, or nil if no such
// verb exists.
func findVerb(st *model.State, word string) *model.Object {
	for _, o := range st.Objects() {
		if !isDescendant(st, o, "__verb") {
			continue
		}
		if verbMatches(st, o, word) {
			return o
		}
	}
	return nil
}

// verbMatches reports whether word names the verb o: its `name` field directly,
// or one of its `syn` synonyms.
func verbMatches(st *model.State, o *model.Object, word string) bool {
	if objectNamed(st, o, word) {
		return true
	}
	return synMatches(st, o, word)
}

// synMatches reports whether word matches any of object o's `syn` synonyms. The
// `syn` field holds a single value or an array of values; each synonym is either
// a plain string (used for verbs which do not decline) or a reference (used when
// a helper object is needed, e.g. for a noun that declines: the helper object
// carries the declinable `.name`, and the reference resolves back to it).
func synMatches(st *model.State, o *model.Object, word string) bool {
	v, ok := st.Lookup(o, "syn")
	if !ok {
		return false
	}
	if v.Kind == model.KindArray {
		for _, e := range v.Array {
			if synValueMatches(st, e, word) {
				return true
			}
		}
		return false
	}
	return synValueMatches(st, v, word)
}

// synValueMatches reports whether a single synonym value matches word: a string
// is matched literally; a reference resolves to the referenced object's `name`.
func synValueMatches(st *model.State, v *model.Value, word string) bool {
	switch v.Kind {
	case model.KindString:
		return v.Str == word
	case model.KindRef:
		ref := st.Get(v.Ref)
		return ref != nil && objectNamed(st, ref, word)
	}
	return false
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

// GameObjects returns the objects that inherit (transitively) from the stdlib's
// `__game` root — the candidate game objects. A released game has exactly one;
// grifec enforces that. The base `__game` object itself is not included.
func GameObjects(st *model.State) []*model.Object {
	var out []*model.Object
	for _, o := range st.Objects() {
		if isDescendant(st, o, "__game") {
			out = append(out, o)
		}
	}
	return out
}

// GameObject returns the game's root object — the author's inheritor of the
// stdlib `__game` that carries the overrides for the manifest metadata
// (title/author/extra) and the lifecycle hooks. Hooks and relative field
// references (e.g. `.title`) must be resolved against this object rather than
// the base `__game` for the overrides to take effect. It falls back to the base
// `__game` when the state has no inheritor (raw states and tests), and to nil
// when there is no `__game` object at all.
func GameObject(st *model.State) *model.Object {
	if objs := GameObjects(st); len(objs) > 0 {
		return objs[0]
	}
	return st.Get("__game")
}
