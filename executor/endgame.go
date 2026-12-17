// Game-over handling: once the game's root object reports `.ended == true`, the
// executor stops accepting ordinary commands. The only commands that still run
// are those whose verb carries `game_end: true` (a flag the game author sets on
// the verbs that may run after the game is over — the stdlib sets it on the
// `exit` verb). Any other command is answered with the game's `.end_error`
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

// verbAllowsEnd reports whether the verb carries `game_end` set to a truthy
// value. It is the opt-in flag a game author sets on commands that may still
// run once the game has ended (the stdlib's `exit` verb carries `game_end:
// true`). Absent or false disables running the verb after the game is over.
func verbAllowsEnd(st *model.State, verb *model.Object) bool {
	if verb == nil {
		return false
	}
	v, ok := st.Lookup(verb, "game_end")
	if !ok {
		return false
	}
	// Only `none` and the boolean `false` are falsy; any other value (a bool
	// `true`, a string, a number) is truthy — matching the interpreter's `truthy`.
	switch v.Kind {
	case model.KindNone, model.KindBool:
		return v.Kind == model.KindBool && v.Bool
	default:
		return true
	}
}
