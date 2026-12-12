package executor

import (
	"strings"
	"testing"
)

// These tests exercise the verb `.template`/role parsing described in
// architecture-stdlib.md §8, using small self-contained states (no stdlib).

// markedGame exercises a verb with one marked role (`на`, objects must inherit
// `surface`): explicit-marker commands, inferred-marker (echo) commands, and a
// "wrong class" argument.
func markedGame(t *testing.T) string {
	t.Helper()
	return `
room:
sky: room

surface:
table: surface
.name: стол

container:
box: container
.name: ящик

__verb:
lay: __verb
.name: положить
.template: @where
.do: where => { "положил на " + where.name }
where:
.names: на
.of: surface

__player:
.location: @room
`
}

// TestMarkedRoleExplicit checks that a marked role filled with its marker
// produces no echo line.
func TestMarkedRoleExplicit(t *testing.T) {
	st := buildState(t, markedGame(t))
	res := Step(st, "положить на стол")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if strings.HasPrefix(res.Text, "(") {
		t.Fatalf("explicit marker must not be echoed, got %q", res.Text)
	}
	if res.Text != "положил на стол" {
		t.Fatalf("Text = %q, want %q", res.Text, "положил на стол")
	}
}

// TestMarkedRoleInferredEcho checks that when the player omits the marker but
// the bare token fits the role's `.of` class, the executor infers the marker and
// echoes the corrected command in parentheses as the first printed line.
func TestMarkedRoleInferredEcho(t *testing.T) {
	st := buildState(t, markedGame(t))
	res := Step(st, "положить стол")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if !strings.HasPrefix(res.Text, "(положить на стол)") {
		t.Fatalf("Text = %q, want it to start with the echoed command", res.Text)
	}
	if !strings.Contains(res.Text, "положил на стол") {
		t.Fatalf("Text = %q, want the verb result body", res.Text)
	}
}

// TestMarkedRoleWrongClass checks that a token resolving to an object of the
// wrong class (not inheriting the role's `.of`) is reported as an unknown noun
// rather than silently bound. (With no __game hook this surfaces as an error.)
func TestMarkedRoleWrongClass(t *testing.T) {
	st := buildState(t, markedGame(t))
	// "ящик" is a container, not a surface, so it cannot fill the `на`/`surface`
	// role; the role stays empty and the token is left unmatched.
	res := Step(st, "положить ящик")
	if res.Err == nil {
		t.Fatalf("expected an error, got %+v", res)
	}
	if !strings.Contains(res.Err.Error(), "ящик") {
		t.Fatalf("Err = %q, want it to mention the unmatched word", res.Err)
	}
}

// bareGame: a verb with no `.template` at all (like the stdlib's look_around,
// exit, help or the direction verbs). It takes no positional arguments.
func bareGame(t *testing.T) string {
	t.Helper()
	return `
room:
__verb:
ping: __verb
.name: пинг
.do: "понг"
__player:
.location: @room
`
}

// TestBareVerbIgnoresTrailingWords checks that a template-less verb ignores any
// trailing words rather than treating them as subjects.
func TestBareVerbIgnoresTrailingWords(t *testing.T) {
	st := buildState(t, bareGame(t))
	res := Step(st, "пинг лишнее")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if res.Text != "понг" {
		t.Fatalf("Text = %q, want %q", res.Text, "понг")
	}
}

// requiredGame: a verb with a required (non-optional) bare role.
func requiredGame(t *testing.T) string {
	t.Helper()
	return `
room:
__verb:
need: __verb
.name: дай
.template: @what
.do: x => { if not x { "пусто" } else { "есть" } }
what:
__player:
.location: @room
`
}

// TestMissingRequiredRoleCallsDoWithNone checks that a missing required role is
// materialized as `none` and `do` is still called: the verb phrases its own
// message (no engine-side "required role" rejection).
func TestMissingRequiredRoleCallsDoWithNone(t *testing.T) {
	st := buildState(t, requiredGame(t))
	res := Step(st, "дай")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if res.Text != "пусто" {
		t.Fatalf("Text = %q, want %q", res.Text, "пусто")
	}
}

// optionalGame: a verb with an optional bare role, like the stdlib's `look`.
func optionalGame(t *testing.T) string {
	t.Helper()
	return `
room:
key: 
.name: ключ

__verb:
see: __verb
.name: смотреть
.template: [@what]
.optional: [@what]
.do: x => { if not x { "кругом" } else { "объект" } }
what:
__player:
.location: @room
`
}

// TestOptionalBareRole checks that an omitted optional role becomes `none` (the
// verb sees a falsy value) and that filling it binds the object.
func TestOptionalBareRole(t *testing.T) {
	st := buildState(t, optionalGame(t))

	res := Step(st, "смотреть")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if res.Text != "кругом" {
		t.Fatalf("Text = %q, want %q (omitted optional role)", res.Text, "кругом")
	}

	res = Step(st, "смотреть ключ")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if res.Text != "объект" {
		t.Fatalf("Text = %q, want %q (filled optional role)", res.Text, "объект")
	}
}

// TestStdlibRoleScenarios drives the real stdlib (`go`, `look`, `look_around`,
// a bare direction verb) via loadGame for a few end-to-end commands.
func TestStdlibRoleScenarios(t *testing.T) {
	// "осмотреться" is a bare verb with no template; it describes the current
	// room. The player starts in the kitchen.
	res := Step(loadGame(t), "осмотреться")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	wantLook := "<b>Кухня</b>\nУютная кухня, отделанная деревом. У стены разведённый камин, а посередине кухни — дубовый стол.\n<i>Выходы: восток</i>"
	if res.Text != wantLook {
		t.Fatalf("осмотреться Text = %q, want %q", res.Text, wantLook)
	}

	// A bare direction word resolves to the `east` verb (no template) and moves
	// the player east — with no echo (no role parsing on a bare verb).
	res = Step(loadGame(t), "восток")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if strings.HasPrefix(res.Text, "(") {
		t.Fatalf("bare direction verb must not be echoed, got %q", res.Text)
	}
	wantCellar := "<b>Погреб кухни</b>\nЗдесь сыро и прохладно.\n<i>Выходы: запад</i>"
	if res.Text != wantCellar {
		t.Fatalf("восток Text = %q, want %q", res.Text, wantCellar)
	}

	// "идти на восток" (explicit marker via the `go` verb) is echoed only when
	// the marker is inferred — here it is written out, so no echo.
	res = Step(loadGame(t), "идти на восток")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if strings.HasPrefix(res.Text, "(") {
		t.Fatalf("explicit marker must not be echoed, got %q", res.Text)
	}
	if res.Text != wantCellar {
		t.Fatalf("идти на восток Text = %q, want %q", res.Text, wantCellar)
	}
}