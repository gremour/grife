// Game-over handling: once the game's root object reports `.ended == true`, the
// executor stops accepting ordinary commands. The only commands that still run
// are those whose verb carries `game_end: true` or `past_end: true` — flags the
// game author sets on verbs that may run after the game is over. The stdlib sets
// `game_end: true` on the `exit` verb (to leave the session) and `past_end: true`
// on the `undoes` verb (so the player can still roll back the final turn after
// the game has ended). Any other command is answered with the game's `.end_error`
// message.
package executor

import (
	"github.com/gremour/grife/interpreter"
	"github.com/gremour/grife/model"
)

// gameEnded reports whether the game's root object carries `.ended` set to
// true. It is a plain field the author flips (typically by calling the stdlib
// `*game.end` hook) when the game reaches a terminal state; an absent field or
// a missing root object reads as "not ended".
func gameEnded(st *model.State) bool {
	game := GameObject(st)
	if game == nil {
		return false
	}
	v, ok := st.Lookup(game, "ended")
	return ok && v.Kind == model.KindBool && v.Bool
}

// endErrorText returns the game's `.end_error` message as a plain string, or ""
// when the game has no such field. It is the text shown to the player for any
// command attempted after the game has ended.
func endErrorText(st *model.State) string {
	game := GameObject(st)
	if game == nil {
		return ""
	}
	v, ok := st.Lookup(game, "end_error")
	if !ok {
		return ""
	}
	s, err := interpreter.ToString(v)
	if err != nil {
		return v.Str
	}
	return s
}

// verbAllowsEnd reports whether the verb is allowed to run once the game has
// ended. A verb opts in by setting either `game_end` or `past_end` to a truthy
// value: `game_end` marks commands that may still run after the game is over
// (the stdlib's `exit` verb), and `past_end` is the same opt-in used for
// bookkeeping commands the player must still be able to issue after the final
// turn — the stdlib sets it on `undoes` so the session's last move can be rolled
// back once the game is done. Absent or falsy both disables running the verb
// after the game is over.
func verbAllowsEnd(st *model.State, verb *model.Object) bool {
	if verb == nil {
		return false
	}
	return truthyFlag(st, verb, "game_end") || truthyFlag(st, verb, "past_end")
}

// truthyFlag reports whether the verb carries the named field set to a truthy
// value. Only `none` and the boolean `false` are falsy; any other value (a bool
// `true`, a string, a number) is truthy — matching the interpreter's `truthy`.
func truthyFlag(st *model.State, verb *model.Object, field string) bool {
	v, ok := st.Lookup(verb, field)
	if !ok {
		return false
	}
	switch v.Kind {
	case model.KindNone, model.KindBool:
		return v.Kind == model.KindBool && v.Bool
	default:
		return true
	}
}
