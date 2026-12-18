package executor

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gremour/grife/internal/grifetest"
	"github.com/gremour/grife/interpreter"
	"github.com/gremour/grife/model"
	"github.com/gremour/grife/parser"
	"github.com/gremour/grife/serializer"
)

// loadGame builds a State from the Russian stdlib and the sample game, the same
// way the player would for the kitchen↔cellar scenario.
func loadGame(t *testing.T) *model.State {
	t.Helper()
	p := parser.New()
	grifetest.AddFiles(t, p, "../stdlib/stdru", "../examples/testgame.grife")
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("finalize: %v", err)
	}
	return st
}

// buildState parses an inline grife snippet into a State (used for small,
// self-contained executor cases that do not need the stdlib).
func buildState(t *testing.T, src string) *model.State {
	t.Helper()
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	return st
}

// reported text (the verb result) on stdout, with no Err and no Exit.
func TestStepSuccess(t *testing.T) {
	st := loadGame(t)

	res := Step(st, "идти восток")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if res.Exit {
		t.Fatal("a normal command must not stop the loop")
	}
	// "идти восток" has no marker, but `go`'s role expects one («на»): the
	// executor infers the forgotten preposition and echoes the corrected command
	// as the first printed line, before the room's description.
	want := "(идти на восток)\n<b>Погреб кухни</b>\nЗдесь сыро и прохладно.\nЗдесь пусто\n<i>Выходы: запад</i>."
	if res.Text != want {
		t.Fatalf("Text = %q, want %q", res.Text, want)
	}
}

// TestStepUnknownVerb checks that a command matching no verb is answered by the
// game's `*game.unknown_verb` hook (from the stdlib) instead of a hard-coded
// error, and that it does not stop the loop.
func TestStepUnknownVerb(t *testing.T) {
	st := loadGame(t)
	res := Step(st, "полететь")
	if res.Err != nil {
		t.Fatalf("expected no Err (the hook answers), got %v", res.Err)
	}
	if !strings.Contains(res.Text, "Не понимаю глагол") {
		t.Fatalf("Text = %q, want the unknown_verb hook's message", res.Text)
	}
	if res.Exit {
		t.Fatal("unknown verb must not stop the loop")
	}
}

// TestUndoRollsBackTurn checks the session undo mechanism end to end, following
// the player-loop turn protocol (SnapshotTurn + Step). A real turn that mutates
// state (moving the player) is rolled back by the "отменить" verb; with no
// history there is nothing to undo.
func TestUndoRollsBackTurn(t *testing.T) {
	st := loadGame(t)
	loc := func() string {
		p := st.Get("player")
		v, _ := st.Lookup(p, "location")
		if v == nil {
			return ""
		}
		return v.Ref
	}
	if loc() != "kitchen" {
		t.Fatalf("start location = %q, want kitchen", loc())
	}

	// First turn ever, with an empty history: nothing to undo.
	SnapshotTurn(st)
	if res := Step(st, "отменить"); res.Err != nil {
		t.Fatalf("отменить (empty history): %v", res.Err)
	} else if !strings.Contains(res.Text, "Дальше не отменить") {
		t.Fatalf("empty-history text = %q, want 'Дальше не отменить'", res.Text)
	}
	if loc() != "kitchen" {
		t.Fatalf("location changed with nothing to undo: %q", loc())
	}

	// A real turn: go east from the kitchen into the cellar.
	SnapshotTurn(st)
	if res := Step(st, "идти восток"); res.Err != nil {
		t.Fatalf("идти восток: %v", res.Err)
	}
	if loc() != "cellar" {
		t.Fatalf("after go: location = %q, want cellar", loc())
	}

	// Undo that turn: back to the kitchen.
	SnapshotTurn(st)
	res := Step(st, "отменить")
	if res.Err != nil {
		t.Fatalf("отменить: %v", res.Err)
	}
	if !strings.Contains(res.Text, "Ход отменен") {
		t.Fatalf("undo text = %q, want 'Ход отменен'", res.Text)
	}
	if loc() != "kitchen" {
		t.Fatalf("after undo: location = %q, want kitchen", loc())
	}
}

// TestUndoSurvivesSaveLoad checks that a mid-session save (a full serializer
// round trip) keeps the turn history: reloading the state and playing on still
// lets the player undo the moves made before the save.
func TestUndoSurvivesSaveLoad(t *testing.T) {
	st := loadGame(t)
	loc := func(s *model.State) string {
		v, _ := s.Lookup(s.Get("player"), "location")
		if v == nil {
			return ""
		}
		return v.Ref
	}

	// A real turn: move into the cellar.
	SnapshotTurn(st)
	if res := Step(st, "идти восток"); res.Err != nil {
		t.Fatalf("идти восток: %v", res.Err)
	}
	if loc(st) != "cellar" {
		t.Fatalf("before save: location = %q, want cellar", loc(st))
	}

	// "Save" the session (full serialization carries the history) and "load" it.
	wantSnap := len(st.History.Stack)
	wantLimit := st.History.Limit
	wire, err := serializer.Marshal(st)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	back, err := serializer.Unmarshal(wire)
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if back.History == nil || len(back.History.Stack) != wantSnap || back.History.Limit != wantLimit {
		t.Fatalf("loaded session did not preserve undo history: got %+v, want %d snapshots / limit %d",
			back.History, wantSnap, wantLimit)
	}
	if loc(back) != "cellar" {
		t.Fatalf("after load: location = %q, want cellar", loc(back))
	}

	// Undo still works on the reloaded state.
	SnapshotTurn(back)
	res := Step(back, "отменить")
	if res.Err != nil {
		t.Fatalf("отменить after load: %v", res.Err)
	}
	if !strings.Contains(res.Text, "Ход отменен") {
		t.Fatalf("undo after load text = %q, want 'Ход отменен'", res.Text)
	}
	if loc(back) != "kitchen" {
		t.Fatalf("after undo on loaded state: location = %q, want kitchen", loc(back))
	}
}

// TestUndoDepth verifies that exactly undoDepth consecutive undos rewind that
// many real turns, and that the (undoDepth+1)-sized history keeps the transient
// pre-undo snapshot from shrinking the real depth.
func TestUndoDepth(t *testing.T) {
	st := buildState(t, `
verb:
undo_verb: verb
.name: отменить
.do: => { if builtin.undo() { "Отменено." } else { "Нечего отменять." } }
.fast: true
room:
player:
.location: @room
bump: verb
.name: стук
.count: 0
.do: => { .count = .count + 1; "стукнул" }
`)
	count := func() int {
		v, ok := st.Lookup(st.Get("bump"), "count")
		if !ok || v == nil {
			return -1
		}
		return int(v.Int)
	}

	// Advance 5 real turns, one snapshot per turn (as the player loop does).
	for i := 1; i <= 5; i++ {
		if err := SnapshotTurn(st); err != nil {
			t.Fatalf("SnapshotTurn %d: %v", i, err)
		}
		if res := Step(st, "стук"); res.Err != nil {
			t.Fatalf("стук %d: %v", i, res.Err)
		}
		if count() != i {
			t.Fatalf("after turn %d count = %d, want %d", i, count(), i)
		}
	}

	// Each undo rewinds exactly one turn back to count-1.
	for u := 1; u <= undoDepth; u++ {
		if err := SnapshotTurn(st); err != nil {
			t.Fatalf("SnapshotTurn undo %d: %v", u, err)
		}
		if res := Step(st, "отменить"); res.Err != nil {
			t.Fatalf("отменить %d: %v", u, res.Err)
		}
		if want := 5 - u; count() != want {
			t.Fatalf("after undo %d count = %d, want %d", u, count(), want)
		}
	}

	// One more undo has nothing left to rewind: no-op, message, state intact.
	if err := SnapshotTurn(st); err != nil {
		t.Fatalf("SnapshotTurn final: %v", err)
	}
	res := Step(st, "отменить")
	if res.Err != nil {
		t.Fatalf("final отменить: %v", res.Err)
	}
	if !strings.Contains(res.Text, "Нечего отменять") {
		t.Fatalf("final undo text = %q, want 'Нечего отменять'", res.Text)
	}
	if count() != 0 {
		t.Fatalf("final count = %d, want 0", count())
	}
}

// TestStepUnknownVerbFallback checks a state with no *game (hence no
// unknown_verb hook) still reports an unknown verb rather than going silent.
func TestStepUnknownVerbFallback(t *testing.T) {
	st := buildState(t, "room:\nplayer:\n.location: @room")
	res := Step(st, "полететь")
	if res.Err == nil {
		t.Fatalf("expected an Err without a *game hook, got %+v", res)
	}
	if !strings.Contains(res.Err.Error(), "unknown verb") {
		t.Fatalf("Err = %q, want it to mention 'unknown verb'", res.Err)
	}
}

// TestStepUnknownSubject checks that a command whose verb exists but whose
// subject names no object is answered by the `*game.unknown_noun` hook.
func TestStepUnknownSubject(t *testing.T) {
	st := loadGame(t)
	res := Step(st, "идти подвал")
	if res.Err != nil {
		t.Fatalf("expected no Err (the hook answers), got %v", res.Err)
	}
	if !strings.Contains(res.Text, "Не знаю предмета") {
		t.Fatalf("Text = %q, want the unknown_noun hook's message", res.Text)
	}
	if res.Exit {
		t.Fatal("unknown subject must not stop the loop")
	}
}

// TestStepUnknownNounFallback checks a state with no *game hook still reports
// a missing subject: a verb with a role whose argument names no object.
func TestStepUnknownNounFallback(t *testing.T) {
	st := buildState(t, "verb:\nfoo: verb\n.name: фы\n.template: @what\nwhat:\n.do: what => { \"ок\" }\nroom:\nplayer:\n.location: @room")
	res := Step(st, "фы подвал")
	if res.Err == nil {
		t.Fatalf("expected an Err without a *game hook, got %+v", res)
	}
	if !strings.Contains(res.Err.Error(), "no подвал here") {
		t.Fatalf("Err = %q, want it to mention the missing subject", res.Err)
	}
}

// TestStepUnknownNounNotMarker checks that, when a role marker (a preposition
// like "в") precedes an unresolvable noun, the unknown-subject reply names the
// noun, not the marker: "фы предмет в коробка" must report "no коробка here",
// not "no в here". A marker is a role word, never the object the player means.
func TestStepUnknownNounNotMarker(t *testing.T) {
	src := "" +
		"verb:\n" +
		"foo: verb\n" +
		".name: фы\n" +
		".template: @what @onto\n" +
		"do: what, onto => { \"угу\" }\n" +
		"what:\n" +
		"onto:\n" +
		".names: в\n" +
		"item:\n" +
		".name: предмет\n" +
		"room:\n" +
		"player:\n" +
		".location: @room\n" +
		".inv: [@item]\n"
	st := buildState(t, src)

	// `what` resolves "предмет"; "в" is an onto-marker; "коробка" is unknown.
	res := Step(st, "фы предмет в коробка")
	if res.Err == nil {
		t.Fatalf("expected an Err (no *game hook), got %+v", res)
	}
	if !strings.Contains(res.Err.Error(), "no коробка here") {
		t.Fatalf("Err = %q, want it to name 'коробка', not the marker 'в'", res.Err)
	}

	// An unresolvable bare noun (no marker involved) is still reported directly.
	res = Step(st, "фы предмет стул")
	if res.Err == nil {
		t.Fatalf("expected an Err, got %+v", res)
	}
	if !strings.Contains(res.Err.Error(), "no стул here") {
		t.Fatalf("Err = %q, want it to name 'стул'", res.Err)
	}
}

// TestStepDeclinedSubjectAddressesByCaseForm checks that a subject is resolved
// not only by its nominative `name` but also by its `name_*` case forms
// (§8: "the executor looks up an object not only via `name` but also via the
// `name_*` forms"). `взять шкатулку` names wooden_box by its accusative
// `name_vin` (on_compile filled `name_vin` from `decline_ru("шкатулка","vin")`
// = "шкатулку"), even though the object is declared only as `.name: шкатулка`.
func TestStepDeclinedSubjectAddressesByCaseForm(t *testing.T) {
	st := loadGame(t)
	// grifec runs `on_compile` (which fills the `name_*` forms via decline_ru)
	// before serializing; mirror that so the accusative form exists.
	if _, _, err := OnCompile(st); err != nil {
		t.Fatalf("OnCompile: %v", err)
	}
	res := Step(st, "взять шкатулку")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if strings.Contains(res.Text, "Не вижу здесь") {
		t.Fatalf("accusative 'шкатулку' was not resolved by name_vin: Text = %q", res.Text)
	}
}

// TestStepEndedGameRejectsCommands checks the game-over guard: once the game's
// root object reports `.ended == true`, ordinary commands (both known verbs and
// unknown words) are answered with the game's `.end_error` message, while a
// verb carrying `game_end: true` (the stdlib's `exit`) still runs and stops
// the loop.
func TestStepEndedGameRejectsCommands(t *testing.T) {
	p := parser.New()
	grifetest.AddFiles(t, p, "../stdlib/stdru")
	if err := p.AddFile("game", []byte(`
game: *game
.end_error: Поздно.
player:
.location: @room
`)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("finalize: %v", err)
	}
	if _, _, err := OnCompile(st); err != nil {
		t.Fatalf("OnCompile: %v", err)
	}

	// Before the game ends, the exit command works (and nothing is gated out).
	res := Step(st, "выход")
	if !res.Exit {
		t.Fatalf("before end, 'выход' should stop the loop, got %+v", res)
	}

	// End the game by evaluating the game root's `.end` hook (success=none → the
	// false branch, still setting `.ended = true`), as a verb's code would.
	game := GameObject(st)
	endhook, ok := st.Lookup(game, "end")
	if !ok || endhook.Kind != model.KindFunction || endhook.Fn.BodyAst == nil {
		t.Fatalf("game has no usable .end hook: %+v", endhook)
	}
	if _, _, _, _, _, err := interpreter.EvaluateMethod(st, game, endhook.Fn.BodyAst, endhook.Fn.Params, []*model.Value{model.NewValueNone()}, false, "end"); err != nil {
		t.Fatalf("game.end: %v", err)
	}

	// A known verb is refused with the game's end_error text.
	res = Step(st, "взять волка")
	if res.Err != nil || res.Exit {
		t.Fatalf("after end, a normal verb should answer end_error, got %+v", res)
	}
	if !strings.Contains(res.Text, "Поздно.") {
		t.Fatalf("after end, a normal verb should print end_error, got %q", res.Text)
	}

	// An unknown word is refused too (no unknown_verb hook is consulted).
	res = Step(st, "zzz несуществующее")
	if res.Err != nil || res.Exit {
		t.Fatalf("after end, an unknown verb should answer end_error, got %+v", res)
	}
	if !strings.Contains(res.Text, "Поздно.") {
		t.Fatalf("after end, an unknown verb should print end_error, got %q", res.Text)
	}

	// The exit command still works after the game has ended.
	res = Step(st, "выход")
	if !res.Exit {
		t.Fatalf("after end, 'выход' should still stop the loop, got %+v", res)
	}
}

// TestUndoAfterGameEnd checks that the "отменить" verb still works once the game
// has ended: it carries `past_end: true`, so the endgame guard lets it through,
// and rolling back the final turn clears `.ended` and returns the player to the
// state of the turn before it. A normal verb is still blocked with `.end_error`.
func TestUndoAfterGameEnd(t *testing.T) {
	st := loadGame(t)
	loc := func() string {
		v, _ := st.Lookup(st.Get("player"), "location")
		if v == nil {
			return ""
		}
		return v.Ref
	}

	// A real turn: move into the cellar.
	if err := SnapshotTurn(st); err != nil {
		t.Fatalf("SnapshotTurn (move): %v", err)
	}
	if res := Step(st, "идти восток"); res.Err != nil {
		t.Fatalf("идти восток: %v", res.Err)
	}
	if loc() != "cellar" {
		t.Fatalf("after move: location = %q, want cellar", loc())
	}

	// The game ends on the following turn (a verb's `do` calls the stdlib
	// `*game.end` hook).
	if err := SnapshotTurn(st); err != nil {
		t.Fatalf("SnapshotTurn (end): %v", err)
	}
	game := GameObject(st)
	endhook, ok := st.Lookup(game, "end")
	if !ok || endhook.Kind != model.KindFunction || endhook.Fn.BodyAst == nil {
		t.Fatalf("game has no usable .end hook: %+v", endhook)
	}
	if _, _, _, _, _, err := interpreter.EvaluateMethod(st, game, endhook.Fn.BodyAst, endhook.Fn.Params, []*model.Value{model.NewValueNone()}, false, "end"); err != nil {
		t.Fatalf("game.end: %v", err)
	}
	if !gameEnded(st) {
		t.Fatal("game should be ended after the .end hook")
	}

	// A verb without the flags is refused with the game's end_error text.
	res := Step(st, "взять волка")
	if res.Err != nil || res.Exit {
		t.Fatalf("a normal verb after end should answer end_error, got %+v", res)
	}
	if !strings.Contains(res.Text, "Игра уже окончена") {
		t.Fatalf("a normal verb after end should print end_error, got %q", res.Text)
	}

	// The "отменить" verb (past_end: true) still runs and rolls the final turn back.
	if err := SnapshotTurn(st); err != nil {
		t.Fatalf("SnapshotTurn (undo): %v", err)
	}
	res = Step(st, "отменить")
	if res.Err != nil {
		t.Fatalf("отменить after end: %v", res.Err)
	}
	if !strings.Contains(res.Text, "Ход отменен") {
		t.Fatalf("undo after end text = %q, want 'Ход отменен'", res.Text)
	}
	// The ended flag is gone: we rolled back into the turn before the game ended,
	// so play can continue from there.
	if gameEnded(st) {
		t.Fatal("undoing the final turn must clear the ended flag")
	}
	if loc() != "cellar" {
		t.Fatalf("after undo: location = %q, want cellar", loc())
	}
	// The game is playable again.
	if res := Step(st, "идти запад"); res.Err != nil {
		t.Fatalf("play after undo: %v", res.Err)
	}
	if loc() != "kitchen" {
		t.Fatalf("play after undo: location = %q, want kitchen", loc())
	}
}

// TestStepRnDeclinesBareNoun checks that rendering an object whose name is a
// single bare noun (no `.name_format`) in a requested non-nominative case uses
// the ready `name_<case>` form, not the nominative `.name` (§7.5: `key.rn("rod")`
// → "ключа"). `залезть в лодку` must render the container as "лодку", not "лодка".
func TestStepRnDeclinesBareNoun(t *testing.T) {
	p := parser.New()
	grifetest.AddFiles(t, p, "../stdlib/stdru")
	if err := p.AddFile("game", []byte(`
boat: surface named
.name: лодка
player:
.location: @room
`)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("finalize: %v", err)
	}
	if _, _, err := OnCompile(st); err != nil {
		t.Fatalf("OnCompile: %v", err)
	}
	// `залезть` is stdru's get_in: "Ты залез в {where.rn(VIN)}".
	res := Step(st, "залезть в лодку")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if res.Text != "Ты залез в лодку." {
		t.Fatalf("Text = %q, want %q", res.Text, "Ты залез в лодку.")
	}
}

// TestStepLookSelfResolvesToPlayer checks that "осмотреть себя" resolves the
// self-subject to the *player inheritor (`player`), not to the `*player` base.
// `*player` carries the shared `name_*` case forms and `describe` behaviour, but
// is non-addressable scaffolding; the inheritor is the object the player
// actually is, so its overridden `.desc` ("Повар. Просто повар." in the sample
// game) must be used rather than the base's (which has no `.desc` at all).
// Without the singleton-base skip in resolveObject, `*player` sorts before
// `player` (`'*'` < `'p'`) and would win the match by its own inherited
// `name_vin: себя`, yielding an empty description.
func TestStepLookSelfResolvesToPlayer(t *testing.T) {
	st := loadGame(t)
	if _, _, err := OnCompile(st); err != nil {
		t.Fatalf("OnCompile: %v", err)
	}
	res := Step(st, "осмотреть себя")
	if res.Err != nil {
		t.Fatalf("осмотреть себя: %v (text=%q)", res.Err, res.Text)
	}
	if !strings.Contains(res.Text, "Повар") {
		t.Fatalf("осмотреть себя Text = %q, want the player's overridden .desc to be used", res.Text)
	}
}

// invIDs returns the object ids in o's `.inv` list.
func invIDs(t *testing.T, st *model.State, o *model.Object) []string {
	t.Helper()
	v, ok := st.Lookup(o, "inv")
	if !ok {
		return nil
	}
	var out []string
	for _, e := range v.Array {
		out = append(out, e.Ref)
	}
	return out
}

// TestVerbsTakePut checks the physical-handling verbs end to end: `take` finds a
// box lying reachable on a table via `find_holder`, `take_from` extracts a key
// from a held container, and `put` places a held item onto a surface ("на") or
// into a container ("в"), with role class filtering routing the marker.
func TestVerbsTakePut(t *testing.T) {
	st := loadGame(t)
	if _, _, err := OnCompile(st); err != nil {
		t.Fatalf("OnCompile: %v", err)
	}
	table := st.Get("table")
	box := st.Get("wooden_box")
	player := st.Get("player")

	// `взять шкатулку` finds the box reachable on the table (kitchen.inv →
	// table.inv) even with no explicit `from`.
	if res := Step(st, "взять шкатулку"); res.Err != nil {
		t.Fatalf("take: %v (text=%q)", res.Err, res.Text)
	}
	if got := invIDs(t, st, table); containsID(got, "wooden_box") {
		t.Fatalf("box still on table after taking it: %v", got)
	}
	if got := invIDs(t, st, player); !containsID(got, "wooden_box") {
		t.Fatalf("box not in inventory after taking it: %v", got)
	}

	// `положить шкатулку на стол` places it back on the surface ("на"→surface).
	if res := Step(st, "положить шкатулку на стол"); res.Err != nil {
		t.Fatalf("put_on: %v (text=%q)", res.Err, res.Text)
	}
	if got := invIDs(t, st, table); !containsID(got, "wooden_box") {
		t.Fatalf("box not back on table after put_on: %v", got)
	}

	// `взять шкатулку со стола` takes it from the surface by the "со" marker.
	if res := Step(st, "взять шкатулку со стола"); res.Err != nil {
		t.Fatalf("take_from surface: %v (text=%q)", res.Err, res.Text)
	}

	// The key was inside the box all along: take_from by the "из" marker pulls
	// it out of the held container, then put puts it back in ("в"→container).
	if res := Step(st, "достать ключ из шкатулки"); res.Err != nil {
		t.Fatalf("take_from container: %v (text=%q)", res.Err, res.Text)
	}
	if got := invIDs(t, st, player); !containsID(got, "ornate_key") {
		t.Fatalf("key not in inventory after take_from: %v", got)
	}
	if res := Step(st, "положить ключ в шкатулку"); res.Err != nil {
		t.Fatalf("put_in: %v (text=%q)", res.Err, res.Text)
	}
	if got := invIDs(t, st, box); !containsID(got, "ornate_key") {
		t.Fatalf("key not back in box after put_in: %v", got)
	}

	// `положить ключ` with no place goes into the room's `.inv`, where it stays
	// reachable for a later bare `take`. First pull the key out of the box.
	kitchen := st.Get("kitchen")
	if res := Step(st, "достать ключ из шкатулки"); res.Err != nil {
		t.Fatalf("take key back out: %v (text=%q)", res.Err, res.Text)
	}
	if res := Step(st, "положить ключ"); res.Err != nil {
		t.Fatalf("put into room: %v (text=%q)", res.Err, res.Text)
	}
	if got := invIDs(t, st, kitchen); !containsID(got, "ornate_key") {
		t.Fatalf("key not in kitchen after bare put: %v", got)
	}
	if res := Step(st, "взять ключ"); res.Err != nil {
		t.Fatalf("take after put into room: %v (text=%q)", res.Err, res.Text)
	}
	if got := invIDs(t, st, player); !containsID(got, "ornate_key") {
		t.Fatalf("key not back in inventory after re-take: %v", got)
	}
}

// yoGame is a self-contained game (mirroring markedGame's minimal form) whose
// player's room holds a `ё`-named object, and a verb `смотреть` that resolves a
// `what` noun. It lets the executor's object look-up be checked for `ё`/`е`
// interchangeability without pulling in the whole stdlib.
func yoGame(t *testing.T) string {
	t.Helper()
	return `
room:
sky: room

verb:
take: verb
.name: смотреть
.template: @what
.do: what => { "смотрит на " + what.name }
what:

*player:
player: *player
.location: @room

tree:
.name: ёлка
.name_vin: ёлку
.syn: ёлочка
`
}

// TestYoInterchangeableInObjectLookup checks that a player can address a ё-named
// object using a `е`-spelled name (and the reverse), via the object's `name`, a
// case form, and a `syn` synonym. The executor's object look-up runs over the
// full object list, so this exercises the shared word-matching path.
func TestYoInterchangeableInObjectLookup(t *testing.T) {
	st := buildState(t, yoGame(t))

	// `ёлка` declared, player spells it `елка` (name via fold).
	if res := Step(st, "смотреть елка"); res.Err != nil {
		t.Fatalf("смотреть елка: unexpected error %v (text=%q)", res.Err, res.Text)
	}
	// Player spells the noun in the accusative case with the other spelling.
	if res := Step(st, "смотреть елку"); res.Err != nil {
		t.Fatalf("смотреть елку: unexpected error %v (text=%q)", res.Err, res.Text)
	}
	// Player spells the synonym with the other spelling.
	if res := Step(st, "смотреть елочка"); res.Err != nil {
		t.Fatalf("смотреть елочка: unexpected error %v (text=%q)", res.Err, res.Text)
	}
	// The reverse pairing must hold too: exact declared `ё` spellings work.
	if res := Step(st, "смотреть ёлка"); res.Err != nil {
		t.Fatalf("смотреть ёлка: unexpected error %v (text=%q)", res.Err, res.Text)
	}
	if res := Step(st, "смотреть ёлочка"); res.Err != nil {
		t.Fatalf("смотреть ёлочка: unexpected error %v (text=%q)", res.Err, res.Text)
	}
}
func containsID(ids []string, id string) bool {
	for _, s := range ids {
		if s == id {
			return true
		}
	}
	return false
}

// TestStepExit checks that the exit verb (which calls the `exit` builtin) stops
// the loop after the turn, without producing output or an error.
func TestStepExit(t *testing.T) {
	st := loadGame(t)
	res := Step(st, "выход")
	if !res.Exit {
		t.Fatalf("expected Exit=true, got %+v", res)
	}
	if res.Text != "" || res.Err != nil {
		t.Fatalf("exit must produce no text/err, got %+v", res)
	}
}

// TestStepStringDo checks that a verb whose `.do` is a plain string (not a
// function) returns that string verbatim as the response. (Loads via the stdlib
// normally, but a self-contained state is enough and immune to other stdlib
// parsing issues.)
func TestStepStringDo(t *testing.T) {
	st := model.NewState()
	verbProto := model.NewObject("verb", nil)
	st.Add(verbProto)
	helper := model.NewObject("helper", []string{"verb"})
	helper.Fields["name"] = model.NewString("справка")
	helper.Fields["do"] = model.NewString("Вот подсказка.\nВторая строка.")
	st.Add(helper)
	player := model.NewObject("player", nil)
	player.Fields["location"] = model.NewRef("player")
	st.Add(player) // player is player itself; its location references itself

	res := Step(st, "справка")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if res.Exit {
		t.Fatal("a normal command must not stop the loop")
	}
	if res.Text != "Вот подсказка.\nВторая строка." {
		t.Fatalf("Text = %q, want the verb's string 'do' verbatim", res.Text)
	}
}

// TestStepDoReturnsNoneMakesNoText checks that a verb whose `do` function returns
// `none` (e.g. one that only mutates state or prints) does NOT render the string
// "none" into the result text, while any print()/bare-string output is kept.
func TestStepDoReturnsNoneMakesNoText(t *testing.T) {
	src := `
room:
kitchen: room

verb:
ping: verb
.name: тап
.do: => {
    "Текст из print-а"
    none
}

*player:
player: *player
.location: @kitchen
`
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	res := Step(st, "тап")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	// The bare-string print remains; the trailing `none` must not strung as "None".
	if strings.Contains(res.Text, "None") || !strings.Contains(res.Text, "Текст из print-а") {
		t.Fatalf("Text = %q, want the printed line only, with no 'None'", res.Text)
	}
}

// hookGameState builds a small game with a `*game` object carrying all three
// lifecycle hooks, so Start/BeforeTurn/AfterTurn can be exercised in isolation.
func hookGameState(t *testing.T) *model.State {
	t.Helper()
	src := `
room:
kitchen: room

*game:
.title: "Тест"
.on_start: => { "СТАРТ" }
.before_turn: verb => { debug("BEFORE") ; "ПРЕД" }
.after_turn: verb => { debug("AFTER") ; "ПОСЛЕ" }

*player:
player: *player
.location: @kitchen
`
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	return st
}

// TestLifecycleHooks checks that *game.on_start runs as part of startup (via
// Start) and that before_turn/after_turn run around each turn. Their text and
// debug output are surfaced like any other result.
func TestLifecycleHooks(t *testing.T) {
	st := hookGameState(t)

	// on_start is appended to the startup output (before the first turn).
	start := Start(st)
	if start.Err != nil {
		t.Fatalf("Start error: %v", start.Err)
	}
	if start.Text != "СТАРТ." {
		t.Fatalf("Start text = %q, want the on_start output", start.Text)
	}

	// before_turn runs before a turn, after on_start.
	bt := BeforeTurn(st, nil)
	if bt.Err != nil {
		t.Fatalf("BeforeTurn error: %v", bt.Err)
	}
	if bt.Text != "ПРЕД." {
		t.Fatalf("BeforeTurn text = %q, want %q", bt.Text, "ПРЕД.")
	}
	if len(bt.Debug) != 1 || bt.Debug[0] != "BEFORE" {
		t.Fatalf("BeforeTurn debug = %v, want [BEFORE]", bt.Debug)
	}

	// after_turn runs after a turn.
	at := AfterTurn(st, nil)
	if at.Err != nil {
		t.Fatalf("AfterTurn error: %v", at.Err)
	}
	if at.Text != "ПОСЛЕ." {
		t.Fatalf("AfterTurn text = %q, want %q", at.Text, "ПОСЛЕ.")
	}
	if len(at.Debug) != 1 || at.Debug[0] != "AFTER" {
		t.Fatalf("AfterTurn debug = %v, want [AFTER]", at.Debug)
	}
}

// TestEndedGameSkipsTurnHooks checks that once the game has ended,
// BeforeTurn/AfterTurn short-circuit to a no-op: the hooks are not run, no text
// or debug is produced, and no side effect (here `.turn` increment) happens.
func TestEndedGameSkipsTurnHooks(t *testing.T) {
	src := `
room:
kitchen: room

verb:

*game:
.turn: 0
.ended: false
.after_turn: verb => { .turn++ ; "AFTER " + str(.turn) }
.before_turn: verb => { "BEFORE " + str(.turn) }

*player:
player: *player
.location: @kitchen
`
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	game := GameObject(st)
	turn := func() int {
		v, _ := st.Lookup(game, "turn")
		return int(v.Int)
	}

	// While the game is not ended the hooks run normally.
	if bt := BeforeTurn(st, nil); bt.Text != "BEFORE 0." {
		t.Fatalf("BeforeTurn before end = %q, want %q", bt.Text, "BEFORE 0.")
	}
	if at := AfterTurn(st, nil); at.Text != "AFTER 1." || turn() != 1 {
		t.Fatalf("AfterTurn before end = %q, turn=%d, want AFTER 1. / turn=1", at.Text, turn())
	}

	// End the game by flipping `.ended` to true.
	ev, _ := st.Lookup(game, "ended")
	ev.Bool = true

	// After the game ends both hooks become silent no-ops with no side effects.
	if bt := BeforeTurn(st, nil); bt.Text != "" || bt.Err != nil || len(bt.Debug) != 0 {
		t.Fatalf("BeforeTurn after end = %+v, want empty result", bt)
	}
	if at := AfterTurn(st, nil); at.Text != "" || at.Err != nil || len(at.Debug) != 0 {
		t.Fatalf("AfterTurn after end = %+v, want empty result", at)
	}
	if turn() != 1 {
		t.Fatalf("turn = %d after ended game, want 1 (after_turn must not run)", turn())
	}
}

// TestTurnHooksReceiveVerb checks that before_turn/after_turn receive the resolved
// verb object as their `verb` argument, so a hook can inspect it (e.g. `verb.fast`).
func TestTurnHooksReceiveVerb(t *testing.T) {
	src := `
room:
kitchen: room

verb:

*game:
.turn: 0
.before_turn: verb => { "before " + verb.name }
.after_turn: verb => { if not verb.fast { .turn++ } ; "state " + str(.turn) }

*player:
player: *player
.location: @kitchen

wait: verb
.name: ждать
.do: "жду"

go: verb
.name: идти
.fast: true
.do: "пошёл"
`
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	turn := func() string {
		v, _ := st.Lookup(st.Get("*game"), "turn")
		return fmt.Sprintf("%d", v.Int)
	}

	// A non-fast verb increments .turn in after_turn.
	at := AfterTurn(st, ResolveVerb(st, "ждать"))
	if at.Err != nil {
		t.Fatalf("AfterTurn error: %v", at.Err)
	}
	if got := turn(); got != "1" {
		t.Fatalf("after non-fast turn .turn = %s, want 1", got)
	}

	// A `.fast: true` verb does not increment .turn.
	at = AfterTurn(st, ResolveVerb(st, "идти"))
	if at.Err != nil {
		t.Fatalf("AfterTurn error: %v", at.Err)
	}
	if got := turn(); got != "1" {
		t.Fatalf("after fast turn .turn = %s, want 1", got)
	}

	// before_turn sees the verb object's name too.
	bt := BeforeTurn(st, ResolveVerb(st, "ждать"))
	if bt.Err != nil {
		t.Fatalf("BeforeTurn error: %v", bt.Err)
	}
	if bt.Text != "Before ждать." {
		t.Fatalf("BeforeTurn text = %q, want %q", bt.Text, "Before ждать.")
	}
}

// TestTurnHooksUnknownVerb checks that when a command matches no verb, the
// before_turn/after_turn hooks still run with `verb` == none without erroring:
// reading a field of none (e.g. `verb.fast`) is `none`, not a runtime error.
func TestTurnHooksUnknownVerb(t *testing.T) {
	src := `
room:
kitchen: room

verb:

*game:
.turn: 0
.after_turn: verb => { if not verb.fast { .turn++ } ; "state " + str(.turn) }

*player:
player: *player
.location: @kitchen
`
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	// ResolveVerb of an unknown word is nil; the hook must still run.
	at := AfterTurn(st, nil)
	if at.Err != nil {
		t.Fatalf("AfterTurn(unknown verb) errored: %v", at.Err)
	}
	if at.Text != "State 1." {
		t.Fatalf("AfterTurn text = %q, want %q", at.Text, "State 1.")
	}
}

// TestStepEmptyLine checks that a blank line is a no-op.
func TestStepEmptyLine(t *testing.T) {
	st := loadGame(t)
	res := Step(st, "   ")
	if res.Text != "" || res.Exit || res.Err != nil {
		t.Fatalf("blank line should be a no-op, got %+v", res)
	}
}

// TestResolveVerbSynonyms checks that a verb matches not only by its `name`
// field but also by its `syn` synonyms, which may be a single value or an array
// of strings and references.
func TestResolveVerbSynonyms(t *testing.T) {
	st := loadGame(t)

	// `go` matches by its `.name: идти` ...
	if v := ResolveVerb(st, "идти"); v == nil || v.ID != "go" {
		t.Fatalf("ResolveVerb(идти) = %v, want the go verb", v)
	}
	// ... and by each string synonym in its `.syn: [иди, пойти]` array.
	for _, w := range []string{"иди", "пойти"} {
		if v := ResolveVerb(st, w); v == nil || v.ID != "go" {
			t.Fatalf("ResolveVerb(%q) = %v, want the go verb", w, v)
		}
	}

	// `look` matches by its `.name: осмотреть` and by its single string synonym
	// `.syn: осм`.
	for _, w := range []string{"осмотреть", "осм"} {
		if v := ResolveVerb(st, w); v == nil || v.ID != "look" {
			t.Fatalf("ResolveVerb(%q) = %v, want the look verb", w, v)
		}
	}

	// Since «осмотреться» became its own verb, `look_around` (which inherits
	// verb), it resolves to that verb, not to a `look` synonym.
	if v := ResolveVerb(st, "осмотреться"); v == nil || v.ID != "look_around" {
		t.Fatalf("ResolveVerb(осмотреться) = %v, want the look_around verb", v)
	}

	// A word matching nobody's name or synonym resolves to nothing.
	if v := ResolveVerb(st, "несуществующий"); v != nil {
		t.Fatalf("ResolveVerb(несуществующий) = %v, want nil", v)
	}
}

// TestResolveVerbSynForms exercises helper synonym objects and single-value
// (non-array) `syn` fields on an inline game, independent of the stdlib's shape.
func TestResolveVerbSynForms(t *testing.T) {
	src := `
room:
kitchen: room

verb:

# A verb whose syn is a single string (not an array).
stop: verb
.name: стоп
.syn: стой

# A verb whose syn holds a single reference.
goNorth: verb
.name: идти
.syn: @northward
northward:
.name: на север

# A verb whose syn is an array of references.
gather: verb
.name: собрать
.syn: [@collect, @grab]
collect:
.name: подобрать
grab:
.name: хватай

*player:
player: *player
.location: @kitchen
`
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	cases := []struct {
		word string
		want string // verb id, or "" for nil
	}{
		{"стоп", "stop"}, {"стой", "stop"},
		{"идти", "goNorth"}, {"на север", "goNorth"},
		{"собрать", "gather"}, {"подобрать", "gather"}, {"хватай", "gather"},
		{"неттакого", ""},
	}
	for _, c := range cases {
		v := ResolveVerb(st, c.word)
		got := ""
		if v != nil {
			got = v.ID
		}
		if got != c.want {
			t.Errorf("ResolveVerb(%q) = %q, want %q", c.word, got, c.want)
		}
	}
}

// TestSynRefOwnerWinsForNoun checks that when a declinable helper word is
// referenced by another object's `.syn` (`.syn: @mouth`), the word resolves to
// the OWNER of the syn (maw), including via the referenced word's case forms —
// and that the referenced helper (mouth) is not itself directly addressable.
func TestSynRefOwnerWinsForNoun(t *testing.T) {
	src := `
room:
*player:
player: *player
.location: @kitchen

verb:
look: verb
.name: осмотреть
.template: @what
.do: what => { "{what}" }

what:

maw:
.name: пасть
.syn: @mouth

mouth:
.name: рот
.name_rod: рта
.name_dat: рту

kitchen: room
.inv: [@maw]
`
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	// «рот» (nominative of the referenced helper) and «рта» (its genitive)
	// resolve to maw, the owner of `.syn: @mouth` — not to mouth itself.
	// `maw` matches directly by its own name.
	for _, cmd := range []string{"осмотреть рот", "осмотреть рта", "осмотреть пасть"} {
		res := Step(st, cmd)
		if res.Err != nil {
			t.Errorf("Step(%q) error: %v", cmd, res.Err)
			continue
		}
		if res.Text != "Maw." {
			t.Errorf("Step(%q) = %q, want the maw owner", cmd, res.Text)
		}
	}
}

// TestNameFormatSelfRefAndHelpers checks that a `.` in `.name_format` is a
// self-reference to the declaring object (the head noun), and that the
// referenced descriptor words are not addressable by their own name — so
// `wolf.name_format: @gray, .` keeps "волк" addressing wolf while "серый" (a
// helper word) resolves to nothing.
func TestNameFormatSelfRefAndHelpers(t *testing.T) {
	src := `
room:
house: room
.inv: [@wolf]

*player:
player: *player
.location: @room

verb:
look: verb
.name: осмотреть
.template: @role_what
.do: what => { "{what}" }

role_what:

wolf:
.name: волк
.name_format: @gray, .

gray:
.name: серый
`
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	// The `.` in `.name_format` resolved to the declaring object (wolf).
	nv, ok := st.Lookup(st.Get("wolf"), "name_format")
	if !ok || nv.Kind != model.KindArray || len(nv.Array) != 2 {
		t.Fatalf("wolf.name_format = %v, want a 2-element array", nv)
	}
	if nv.Array[1].Kind != model.KindRef || nv.Array[1].Ref != "wolf" {
		t.Fatalf("`.name_format` element 2 = %+v, want a self-reference to wolf", nv.Array[1])
	}

	// The head noun remains addressable by its name.
	if res := Step(st, "осмотреть волк"); res.Err != nil || res.Text != "Wolf." {
		t.Errorf("осмотреть волк = %q (err=%v), want Wolf.", res.Text, res.Err)
	}

	// The descriptor word `gray` (helping wolf) is not addressable by name, so
	// "осмотреть серый" resolves to nothing and mentions the unmatched word
	// (with no *game hook this surfaces as an error).
	res := Step(st, "осмотреть серый")
	if res.Err == nil || !strings.Contains(res.Err.Error(), "серый") {
		t.Errorf("осмотреть серый = %q (err=%v), want an unmatched-word error", res.Text, res.Err)
	}
}

// TestTemplateRoleNotAddressableByItsOwnName checks that an object referenced
// by a verb's `.template` (a role) cannot itself be addressed by a name, even
// when it declares one — it is structural scaffolding, not an addressable noun.
func TestTemplateRoleNotAddressableByItsOwnName(t *testing.T) {
	src := `
room:
house: room

*player:
player: *player
.location: @room

verb:
look: verb
.name: осмотреть
.template: @role_named
.do: what => { "{what}" }

role_named:
.name: слот
`
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	// The role object referenced in `.template` is not addressable by name.
	res := Step(st, "осмотреть слот")
	if res.Err == nil || !strings.Contains(res.Err.Error(), "слот") {
		t.Errorf("осмотреть слот = %q (err=%v), want an unmatched-word error", res.Text, res.Err)
	}
}

// TestSynRefOwnerWinsForNoun builds on TestCommaLessParents/... to check end to
// end that comma-less reference lists parse and resolve in the executor: the
// head noun self-reference `.` keeps wolf addressable by «волк», while `gray`
// (a helper word) is not.
func TestCommaLessNameFormatEndToEnd(t *testing.T) {
	src := `
room:
house: room
.inv: [@wolf]

*player:
player: *player
.location: @room

verb:
look: verb
.name: осмотреть
.template: @role_what
.do: what => { "{what}" }

role_what:

wild:
.name: дикий
beast:
.name: зверь
gray:
.name: серый
.syn: @wild @beast

wolf:
.name: волк
.name_format: @gray .
`
	st := buildState(t, src)

	if res := Step(st, "осмотреть волк"); res.Err != nil || res.Text != "Wolf." {
		t.Errorf("осмотреть волк = %q (err=%v), want Wolf.", res.Text, res.Err)
	}
	if res := Step(st, "осмотреть серый"); res.Err == nil || !strings.Contains(res.Err.Error(), "серый") {
		t.Errorf("осмотреть серый = %q (err=%v), want an unmatched-word error", res.Text, res.Err)
	}
	// `gray` is the owner of `.syn: @wild @beast`, so a syn word resolves to it.
	if res := Step(st, "осмотреть дикий"); res.Err != nil || res.Text != "Gray." {
		t.Errorf("осмотреть дикий = %q (err=%v), want Gray.", res.Text, res.Err)
	}
}

// TestStartRunsOnlyOnStart checks that executor.Start does not hard-code the
// intro/look startup verbs: their text appears only if the author's on_start
// hook invokes them. Start's sole job is to run the on_start hook.
func TestStartRunsOnlyOnStart(t *testing.T) {
	src := `
room:
kitchen: room

verb:
intro: verb
.do: "WELCOME"
look: verb
.do: "DESC"

*game:
.on_start: => { "ONSTART" }

*player:
player: *player
.location: @kitchen
`
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	res := Start(st)
	if res.Err != nil {
		t.Fatalf("Start error: %v", res.Err)
	}
	if res.Text != "ONSTART." {
		t.Fatalf("Start text = %q, want only the on_start output (welcome/desc must not be auto-added)", res.Text)
	}
}

// TestHooksRunOnInheritor checks that the lifecycle hooks resolve against the
// author's inheritor of `*game` rather than the stdlib base: on_start and
// before_turn called on `game` pick up `game`'s overrides, and a relative field
// read (`.title`) inside a hook returns the inheritor's value.
func TestHooksRunOnInheritor(t *testing.T) {
	src := `
room:
kitchen: room

*game:
.title: "Баз"
.on_start: => { "BASE" }
.before_turn: verb => { "BASE BEFORE " + .title }

game: *game
.title: "Игра"
.on_start: => { "СТАРТ " + .title }
.before_turn: verb => { "ПРЕД " + .title }
.turn: 0

*player:
player: *player
.location: @kitchen
`
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	// on_start comes from the inheritor (not the base's "BASE"), and its relative
	// .title resolves to the inheritor's value.
	start := Start(st)
	if start.Err != nil {
		t.Fatalf("Start error: %v", start.Err)
	}
	if start.Text != "СТАРТ Игра." {
		t.Fatalf("Start text = %q, want the inheritor's on_start output", start.Text)
	}

	// before_turn likewise runs on the inheritor and sees its .title.
	bt := BeforeTurn(st, nil)
	if bt.Err != nil {
		t.Fatalf("BeforeTurn error: %v", bt.Err)
	}
	if bt.Text != "ПРЕД Игра." {
		t.Fatalf("BeforeTurn text = %q, want the inheritor's override with .title resolved", bt.Text)
	}
}

// TestStepRequiresPlayer checks that a state without player is reported as an
// error rather than being processed.
func TestStepRequiresPlayer(t *testing.T) {
	st := model.NewState()
	res := Step(st, "идти восток")
	if res.Err == nil {
		t.Fatalf("expected an Err, got %+v", res)
	}
	if !strings.Contains(res.Err.Error(), "player") {
		t.Fatalf("Err = %q, want it to mention player", res.Err)
	}
}

// TestValidate checks the executor's contract on the state: a playable state
// must define player whose location is not none but a reference to an existing
// object.
func TestValidate(t *testing.T) {
	kitchen := model.NewObject("kitchen", nil)
	newState := func() *model.State { return model.NewState() }
	withPlayer := func(st *model.State, loc *model.Value) *model.State {
		st.Add(kitchen)
		p := model.NewObject("player", nil)
		p.Fields["location"] = loc
		st.Add(p)
		return st
	}

	cases := []struct {
		name    string
		build   func() *model.State
		wantErr bool
	}{
		{"missing player", func() *model.State {
			return newState()
		}, true},
		{"player without location", func() *model.State {
			st := newState()
			st.Add(kitchen)
			st.Add(model.NewObject("player", nil))
			return st
		}, true},
		{"location none", func() *model.State {
			return withPlayer(newState(), model.NewValueNone())
		}, true},
		{"location is a string, not a ref", func() *model.State {
			return withPlayer(newState(), model.NewString("kitchen"))
		}, true},
		{"location refs unknown object", func() *model.State {
			return withPlayer(newState(), model.NewRef("nope"))
		}, true},
		{"valid", func() *model.State {
			return withPlayer(newState(), model.NewRef("kitchen"))
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Validate(tc.build())
			if tc.wantErr && err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
