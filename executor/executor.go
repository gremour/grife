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
	"github.com/gremour/grife/serializer"
)

// undoDepth is how many consecutive `undo` commands can rewind the game. The
// session history has to retain one extra snapshot on top of this: each undo
// command's own turn pushes a pre-image that Undo() immediately discards (the
// "что отменяем" boundary), so the history is sized undoDepth+1 to keep that
// transient slot from shrinking the real undo depth.
const undoDepth = 5

// Validate checks that st is a playable game state. It verifies that the state
// defines the player object (the author's inheritor of the stdlib `*player`
// base, named `player`) and that its `location` is not `none` but a
// reference to an existing object (the starting room). This is the executor's
// contract on the state — the parser itself stays game-agnostic. The player
// calls it once on startup (for a released GOB) before entering the loop.
func Validate(st *model.State) error {
	obj := st.Get("player")
	if obj == nil {
		return fmt.Errorf("game state has no player object; declare 'player: *player' with a '.location' pointing at the starting room")
	}
	v, ok := st.Lookup(obj, "location")
	if !ok || v == nil {
		return fmt.Errorf("player has no .location field; set '.location: @<room>' to the starting room")
	}
	if v.Kind == model.KindNone {
		return fmt.Errorf("player.location is 'none'; set it to the starting room, e.g. '.location: @kitchen'")
	}
	if v.Kind != model.KindRef {
		return fmt.Errorf("player.location must be a reference to an object, got %s", v.Kind)
	}
	if st.Get(v.Ref) == nil {
		return fmt.Errorf("player.location references unknown object %q", v.Ref)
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
// game's `*game.on_start` hook. The hook is written in grife and is the single
// point through which a game composes its startup output — e.g. it calls the
// `intro` field for the welcome (the resulting string is printed automatically)
// and returns `look.do()` for the starting location's description. The executor hard-codes no
// startup verbs, so a game is free to welcome the player however it likes. A
// missing `*game` object or `on_start` field is a silent no-op. It is called by
// the player once, before the command loop.
func Start(st *model.State) *Result {
	if err := Validate(st); err != nil {
		return &Result{Err: err}
	}
	text, dbg, err := runHook(st, "on_start")
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	return normalizeResult(text, dbg)
}

// SnapshotTurn records the current state as the pre-image of the next real turn,
// so that the `undo` builtin can roll the game back over it. The player calls it
// once before each real (non-blank) turn — before BeforeTurn runs the
// `before_turn` hook, so undoing reverts the whole turn including hook effects.
// It lazily creates the session turn history and is a no-op guard against
// nothing. Each pre-image is produced by serializer.MarshalSnapshot, which leaves
// the turn history itself out of the bytes: a snapshot must never embed the
// growing undo stack, or the history would bloat as it captures itself. It
// returns any serialization error (which never occurs in practice for an
// in-memory GOB encode).
func SnapshotTurn(st *model.State) error {
	if st.History == nil {
		st.History = model.NewTurnHistory(undoDepth + 1)
	}
	snap, err := serializer.MarshalSnapshot(st)
	if err != nil {
		return err
	}
	st.History.Push(snap)
	return nil
}

// undoState rolls the state back to the snapshot taken at the start of the
// previous turn: it discards the snapshot of the current (the undo command's)
// turn, pops the previous one and copies its contents into the live state. It
// returns false when there is nothing to undo. The live session history is
// preserved (and any fresh snapshots taken after a rollback still stack on top).
func undoState(st *model.State) (bool, error) {
	if st.History == nil {
		return false, nil
	}
	snap, ok := st.History.Undo()
	if !ok {
		return false, nil
	}
	prev, err := serializer.Unmarshal(snap)
	if err != nil {
		return false, err
	}
	// Replace the live state in place rather than swapping the pointer — the
	// caller (the player loop) holds the same *State and reads its maps directly
	// (see model.State). Keep the live history; the snapshot's own history is nil.
	st.ObjectMap = prev.ObjectMap
	st.FunctionMap = prev.FunctionMap
	st.ConstantMap = prev.ConstantMap
	st.Sources = prev.Sources
	return true, nil
}

// Step parses and executes one command line against st. It resolves the verb
// (calling the `*game.unknown_verb` hook when none matches, so a game phrases
// its own message), resolves each subject object by name (calling
// `*game.unknown_noun` when one is missing, or `*game.bad_noun_role` when the
// named object exists but fits no role's class), then calls the verb's `do`
// function with those objects and renders its result. The hooks fall back to
// the executor's default errors when a game has no `*game`/hook.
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
	// Game-over guard: once the game's root reports `.ended == true`, the only
	// commands that still run are those whose verb carries `game_end: true`
	// (the stdlib's `exit` verb does). Every other command — known verb or
	// unknown word alike — is answered with the game's `.end_error` message
	// instead of running.
	if gameEnded(st) && !verbAllowsEnd(st, verb) {
		return normalizeResult(endErrorText(st), nil)
	}
	if verb == nil {
		return fallbackHook(st, "unknown_verb", words[0], fmt.Errorf("unknown verb: %s", words[0]))
	}

	// Bind the words after the verb to the verb's roles (architecture-stdlib.md
	// §8). A verb with a `.template` parses them against its roles; a bare verb
	// (no `.template`) takes no positional arguments. Tokens that fit no role are
	// treated as unknown subjects. When a marked role is filled by a bare token
	// (the player forgot the preposition), the executor reconstructs the command
	// it understood and echoes it in parentheses before the game's output.
	var args []*model.Value
	var correction []string
	if roles, hasTemplate := verbTemplate(st, verb); !hasTemplate {
		args = nil
	} else if len(roles) == 0 {
		// A template present but empty: nothing to bind. Trailing words are
		// ignored rather than treated as subjects (they match no role).
		args = nil
	} else {
		parsed := parseRoles(st, verb, words[0], words[1:])
		if len(parsed.leftover) > 0 {
			w := unknownNounWord(st, verb, parsed.leftover)
			// A leftover noun that names a known object was rejected by every
			// role's `.of` class filter (it exists, but fits no slot — e.g.
			// "положить палец в небо" where `небо` is a `distant`, not a
			// surface/container). Route it to the game's `bad_noun_role` hook;
			// only a token naming no object at all is an `unknown_noun`.
			if resolveObjectByWord(st, w, nonAddressableIDs(st)) != nil {
				return fallbackHook(st, "bad_noun_role", w, fmt.Errorf("the %s does not fit any role", w))
			}
			return fallbackHook(st, "unknown_noun", w, fmt.Errorf("there's no %s here", w))
		}
		args = parsed.args
		correction = parsed.corrected
	}

	// Visibility gate (architecture-stdlib.md §8.10): once a game has populated
	// its `game.visibles`, every resolved role argument must be present there,
	// or the game's `not_visible` hook answers the command in place of running
	// the verb. On top of that, once `game.reachables` is populated, an argument
	// that is visible but not physically reachable is answered by the game's
	// `not_reachable` hook — unless its role declares `.omnireach: true` (e.g.
	// `look`'s `role_what_omnireach`, since one may look at the distant sky). A
	// verb opts out of both with `.handle_not_visible: true`. Both gates are
	// inert until the corresponding list is non-empty (before the first
	// build_visibles/build_reachables), so games that use neither are unaffected.
	if !verbHandlesNotVisible(st, verb) {
		if hidden := notVisibleArg(st, args); hidden != nil {
			return notVisibleResult(st, hidden)
		}
		if unreach := notReachableArg(st, verb, args); unreach != nil {
			return notReachableResult(st, unreach)
		}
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
	// (e.g. move_player writes player.location). It runs as method "do" on the
	// verb, so an overridden verb can call `super()` to reuse its ancestor's body.
	val, dbg, prt, exited, undo, err := interpreter.EvaluateMethod(st, verb, do.Fn.BodyAst, do.Fn.Params, args, false, "do")
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	// If the executor inferred a forgotten marker, surface the corrected command
	// as the first printed line, before the game's own output.
	if len(correction) > 0 {
		prt = append(correction, prt...)
	}
	// The verb's code called the `exit` builtin: the game ends after this turn.
	if exited {
		return &Result{Exit: true, Debug: dbg}
	}
	// The verb's code called the `undo` builtin: roll the state back to the start
	// of the previous turn. The switch happens here, after the run, because a
	// mid-run replacement would leave evaluation holding pointer
	// into a discarded state. The builtin only signals when a rollback is
	// possible, so a miss here is unexpected; treat it as nothing to undo.
	if undo {
		if applied, derr := undoState(st); derr != nil {
			return &Result{Debug: dbg, Err: derr}
		} else if !applied {
			return &Result{Debug: dbg, Err: fmt.Errorf("undo requested but nothing to undo")}
		}
	}
	// A verb whose `do` returns `none` produced no result text (e.g. one that
	// only mutates state or prints); render the printed lines rather than the
	// string "none".
	if val == nil || val.Kind == model.KindNone {
		return normalizeResult(strings.Join(prt, "\n"), dbg)
	}
	text, err := interpreter.ToString(val)
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	return normalizeResult(prependText(text, prt), dbg)
}

// notVisibleResult answers a command whose role argument is not in the game's
// `.visibles`: it runs the `*game.not_visible` hook with a reference to the
// hidden object so the game phrases the message (e.g. "Ты не видишь здесь X.").
// A missing hook or empty text falls back to an executor-level error.
func notVisibleResult(st *model.State, what *model.Value) *Result {
	text, dbg, err := runHook(st, "not_visible", what)
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	if text == "" {
		return &Result{Debug: dbg, Err: fmt.Errorf("not visible: %s", what.Ref)}
	}
	return normalizeResult(text, dbg)
}

// notReachableResult answers a command whose role argument is visible but outside
// the game's `.reachables`: it runs the `*game.not_reachable` hook with a
// reference to the object so the game phrases the message (e.g. "До X не
// дотянуться."). A missing hook or empty text falls back to an executor-level
// error.
func notReachableResult(st *model.State, what *model.Value) *Result {
	text, dbg, err := runHook(st, "not_reachable", what)
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	if text == "" {
		return &Result{Debug: dbg, Err: fmt.Errorf("not reachable: %s", what.Ref)}
	}
	return normalizeResult(text, dbg)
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
	val, dbg, prt, _, _, err := interpreter.EvaluateMethod(st, base, v.Fn.BodyAst, v.Fn.Params, args, false, name)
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
// inheritor of the stdlib `*game` (see GameObject), so overrides take effect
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

// fallbackHook runs an optional `*game` fallback hook (unknown_verb for an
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
	return normalizeResult(text, dbg)
}

// OnCompile runs the game's compile-time `*game.on_compile` hook, if any. It is
// invoked by grifec after a successful parse so it can fill in derived data
// (e.g. missing Russian case forms of object names via decline_ru). The hook may
// mutate the state; because it runs before the state is serialized, those writes
// persist into the released game. Like other hooks it is optional: a missing
// root object or a missing `on_compile` field is a silent no-op.
func OnCompile(st *model.State) (string, []string, error) {
	return runHook(st, "on_compile")
}

// BeforeTurn runs the game's optional `*game.before_turn` hook, if any. It is
// called by the player once before each real (non-blank) turn. The resolved
// verb object (or nil when the command has no matching verb) is passed to the
// hook as its `verb` parameter. Once the game has ended it is a no-op: the
// hook is not run and no text is produced.
func BeforeTurn(st *model.State, verb *model.Object) *Result {
	if gameEnded(st) {
		return &Result{}
	}
	text, dbg, err := runHook(st, "before_turn", verbArg(verb))
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	return normalizeResult(text, dbg)
}

// AfterTurn runs the game's optional `*game.after_turn` hook, if any. It is
// called by the player after each real (non-blank) turn. The resolved verb
// object (or nil when the command has no matching verb) is passed to the hook
// as its `verb` parameter. Once the game has ended it is a no-op: the hook is
// not run and no text is produced.
func AfterTurn(st *model.State, verb *model.Object) *Result {
	if gameEnded(st) {
		return &Result{}
	}
	text, dbg, err := runHook(st, "after_turn", verbArg(verb))
	if err != nil {
		return &Result{Debug: dbg, Err: err}
	}
	return normalizeResult(text, dbg)
}

// verbArg builds the hook argument value for the resolved verb: a reference to
// the verb object, or `none` when there is no verb.
func verbArg(v *model.Object) *model.Value {
	if v == nil {
		return model.NewValueNone()
	}
	return model.NewRef(v.ID)
}

// ResolveVerb returns the verb object (a descendant of `verb`) whose `name`
// matches word, or nil when no verb matches.
func ResolveVerb(st *model.State, word string) *model.Object {
	return findVerb(st, word)
}

// findVerb returns the first object that inherits (transitively) from verb and
// whose `name` — or one of its `syn` synonyms — matches word, or nil if no such
// verb exists.
func findVerb(st *model.State, word string) *model.Object {
	for _, o := range st.Objects() {
		if !isDescendant(st, o, "verb") {
			continue
		}
		if verbMatches(st, o, word) {
			return o
		}
	}
	return nil
}

// verbTemplate returns the verb's `.template` role ids (normalized via asRefs to
// a flat list) and whether the verb declares a template at all. A verb with no
// `.template`, or one explicitly set to `none`, has no roles and takes no
// positional arguments.
func verbTemplate(st *model.State, verb *model.Object) ([]string, bool) {
	v, ok := st.Lookup(verb, "template")
	if !ok || v.Kind == model.KindNone {
		return nil, false
	}
	return asRefs(v), true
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
		return wordSame(v.Str, word)
	case model.KindRef:
		ref := st.Get(v.Ref)
		return ref != nil && objectNamed(st, ref, word)
	}
	return false
}

// caseSuffixes are the oblique Russian case field suffixes, in the canonical
// order of §7.2. The nominative is the base `name` field itself.
var caseSuffixes = []string{"rod", "dat", "vin", "tv", "pr"}

// objectNamed reports whether o's `name` field, or one of its declinable
// `name_*` case forms (`name_rod … name_pr`), equals word. Thus the player can
// address an object in any grammatical case, not just the nominative (§8:
// "the executor looks up an object not only via `name` but also via the
// `name_*` forms").
func objectNamed(st *model.State, o *model.Object, word string) bool {
	if v, ok := st.Lookup(o, "name"); ok && v.Kind == model.KindString && wordSame(v.Str, word) {
		return true
	}
	for _, sfx := range caseSuffixes {
		if v, ok := st.Lookup(o, "name_"+sfx); ok && v.Kind == model.KindString && wordSame(v.Str, word) {
			return true
		}
	}
	return false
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
// `*game` root — the candidate game objects. A released game has exactly one;
// grifec enforces that. The base `*game` object itself is not included.
func GameObjects(st *model.State) []*model.Object {
	var out []*model.Object
	for _, o := range st.Objects() {
		if isDescendant(st, o, "*game") {
			out = append(out, o)
		}
	}
	return out
}

// GameObject returns the game's root object — the author's inheritor of the
// stdlib `*game` that carries the overrides for the manifest metadata
// (title/author/extra) and the lifecycle hooks. Hooks and relative field
// references (e.g. `.title`) must be resolved against this object rather than
// the base `*game` for the overrides to take effect. It falls back to the base
// `*game` when the state has no inheritor (raw states and tests), and to nil
// when there is no `*game` object at all.
func GameObject(st *model.State) *model.Object {
	if objs := GameObjects(st); len(objs) > 0 {
		return objs[0]
	}
	return st.Get("*game")
}
