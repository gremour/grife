package executor

import (
	"strings"
	"testing"

	"github.com/gremour/grife/internal/grifetest"
	"github.com/gremour/grife/model"
	"github.com/gremour/grife/parser"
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

verb:
lay: verb
.name: положить
.template: @where
.do: where => { "положил на " + where.name }
where:
.names: на
.of: surface

*player:
player: *player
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
	if res.Text != "Положил на стол." {
		t.Fatalf("Text = %q, want %q", res.Text, "Положил на стол.")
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
// rather than silently bound. (With no *game hook this surfaces as an error.)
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
verb:
ping: verb
.name: пинг
.do: "понг"
*player:
player: *player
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
verb:
need: verb
.name: дай
.template: @what
.do: x => { if not x { "пусто" } else { "есть" } }
what:
*player:
player: *player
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
	if res.Text != "Пусто." {
		t.Fatalf("Text = %q, want %q", res.Text, "Пусто.")
	}
}

// TestStdlibRoleScenarios drives the real stdlib (`go`, `look`, `look_around`,
// a bare direction verb) via loadGame for a few end-to-end commands.
func TestStdlibRoleScenarios(t *testing.T) {
	// "осмотреться" is a bare verb with no template; it describes the current
	// room. The player starts in the kitchen. The table is `predescribed`, so it
	// is not listed in "Здесь есть..." (its description lives in the room's own
	// desc).
	res := Step(loadGame(t), "осмотреться")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	wantedLook := "<b>Кухня</b>\nУютная кухня, отделанная деревом. У стены разведённый камин, а посередине кухни — дубовый стол.\nЗдесь пусто\n<i>Выходы: восток</i>."
	if res.Text != wantedLook {
		t.Fatalf("осмотреться Text = %q, want %q", res.Text, wantedLook)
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
	wantCellar := "<b>Погреб кухни</b>\nЗдесь сыро и прохладно.\nЗдесь пусто\n<i>Выходы: запад</i>."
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

// describeInvaGame builds a `*game`-less scene with the stdlib room `.describe`
// so we can exercise the "Здесь есть ..." line: a room whose `.inv` holds only
// predescribed items must NOT emit the line at all (it would otherwise read
// "Здесь есть пусто", and it would lack its own trailing period).
func describeInvaGame(t *testing.T, roomInv string) *model.State {
	t.Helper()
	p := parser.New()
	grifetest.AddFiles(t, p, "../stdlib/stdru")
	src := `
troom: room
.title: Комната
.desc: Тут спокойно.
.inv: ` + roomInv + `

stol: surface predescribed
.name: стол

kab: portable
.name: кабачок

osmotr: verb
.name: осмотреть
.do: => { player.location.describe }

player: *player
.location: @troom
`
	if err := p.AddFile("g", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if _, _, err := OnCompile(st); err != nil {
		t.Fatalf("OnCompile: %v", err)
	}
	return st
}

// TestRoomDescribesOnlyDescribable checks that the "Здесь есть ..." line lists
// only describable (non-predescribed) items, and that a room with none of them
// falls back to "Здесь пусто" (describe_inv returns `none`, and the caller
// prints the empty-инventory message itself).
func TestRoomDescribesOnlyDescribable(t *testing.T) {
	// A room whose only item is a predescribed table: "Здесь пусто", not a bogus
	// "Здесь есть пусто".
	st := describeInvaGame(t, "[@stol]")
	res := Step(st, "осмотреть")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if strings.Contains(res.Text, "Здесь есть") {
		t.Fatalf("predescribed-only room must not emit 'Здесь есть', got %q", res.Text)
	}
	if !strings.Contains(res.Text, "Здесь пусто") {
		t.Fatalf("predescribed-only room must say 'Здесь пусто', got %q", res.Text)
	}

	// Control: a room with a describable cabbage still lists it.
	st = describeInvaGame(t, "[@stol @kab]")
	res = Step(st, "осмотреть")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if !strings.Contains(res.Text, "Здесь есть кабачок") {
		t.Fatalf("room with a describable item must list it, got %q", res.Text)
	}
}

// multiwordGame is a self-contained game whose container `maw` is addressed by
// the two-word `name_format` "пасть волка" (head-noun self-reference + the
// `of_wolf` helper). The `put` verb's `в`-marked role must match the whole
// phrase and consume both tokens, leaving no leftover.
func multiwordGame(t *testing.T) string {
	t.Helper()
	return `
room:

container:
maw: container
.name: пасть
.syn: @mouth
.name_format: . @of_wolf

mouth:
.name: рот
.name_rod: рта
.name_dat: рту

of_wolf:
.name: волк
.name_rod: волка
.name_dat: волку

finger:
.name: палец

verb:
what:
put: verb
.name: положить
.template: @what @where
.do: what, where => { if not where { "ничего" } else { "положил в " + where.name } }
where:
.names: в
.of: container

*player:
player: *player
.location: @room
.inv: [@finger]
`
}

func TestMultiwordNameFormatRole(t *testing.T) {
	st := buildState(t, multiwordGame(t))
	// "в пасть волка" resolves `maw` by its two-word phrase; "волка" must not be
	// left over (otherwise it would route to unknown_noun → "Не вижу здесь").
	res := Step(st, "положить палец в пасть волка")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if strings.Contains(res.Text, "Не вижу здесь") {
		t.Fatalf("leftover token in multiword match: Text = %q", res.Text)
	}
	if !strings.Contains(res.Text, "пасть") {
		t.Fatalf("maw not resolved by two-word name: Text = %q", res.Text)
	}
}

func TestMultiwordRoleShortFormStillWorks(t *testing.T) {
	// Addressing the container by just its head noun ("в пасть") must keep
	// working alongside the multiword form.
	st := buildState(t, multiwordGame(t))
	res := Step(st, "положить палец в пасть")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if strings.Contains(res.Text, "Не вижу здесь") {
		t.Fatalf("leftover token: Text = %q", res.Text)
	}
}

func TestMultiwordRoleSynonymHead(t *testing.T) {
	// The head noun of a `name_format` phrase is addressable through a `.syn`
	// synonym too ("в рот волка"), mirroring the single-word path: "рот"
	// resolves via maw.syn == @mouth inside the two-word phrase.
	st := buildState(t, multiwordGame(t))
	for _, cmd := range []string{"положить палец в рот волка", "положить палец в пасть волка"} {
		res := Step(st, cmd)
		if res.Err != nil {
			t.Fatalf("%q: unexpected error: %v", cmd, res.Err)
		}
		if strings.Contains(res.Text, "Не вижу здесь") {
			t.Fatalf("%q: leftover token: Text = %q", cmd, res.Text)
		}
		if !strings.Contains(res.Text, "пасть") {
			t.Fatalf("%q: maw not resolved by phrase: Text = %q", cmd, res.Text)
		}
	}
}

// ontoSurfaceGame is a combined `onto` role whose leaves are on_surface ("на")
// then in_surface ("в"), both accepting a `surface`. It exercises the rule that
// an explicit marker in the input wins over an earlier leaf's inferred-marker
// fallback: "положить козу в лодку" must fill with the "в" leaf and leave no
// leftover "в", rather than letting the "на" leaf swallow the boat and strand
// the written-out marker.
func ontoSurfaceGame(t *testing.T) string {
	t.Helper()
	return `
room:

surface:
boat: surface
.name: лодка
.name_vin: лодку

goat:
.name: коза
.name_vin: козу

verb:
what:
onto:
.roles: @on_surface @in_surface
on_surface:
.names: на
.of: surface
in_surface:
.names: в
.of: surface

put: verb
.name: положить
.template: @what @onto
.do: what, onto => { if not onto { "никуда" } else { "положил в " + onto.name } }

*player:
player: *player
.location: @room
`
}

func TestExplicitMarkerWinsOverInferredFallback(t *testing.T) {
	st := buildState(t, ontoSurfaceGame(t))
	// "в лодку": the explicit "в" marker for the in_surface leaf must win over
	// the on_surface leaf's inferred "на" — the written-out "в" is consumed, not
	// left over as an unmatched noun.
	res := Step(st, "положить козу в лодку")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if strings.Contains(res.Text, "Не вижу здесь") {
		t.Fatalf("explicit 'в' was left over: Text = %q", res.Text)
	}
	if strings.HasPrefix(res.Text, "(") {
		t.Fatalf("explicit marker must not be echoed, got %q", res.Text)
	}
	if !strings.Contains(res.Text, "лод") {
		t.Fatalf("boat not resolved via 'в': Text = %q", res.Text)
	}

	// Control: "на лодку" still resolves via the explicit "на" leaf.
	res = Step(st, "положить козу на лодку")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if strings.HasPrefix(res.Text, "(") {
		t.Fatalf("explicit 'на' must not be echoed, got %q", res.Text)
	}
	if !strings.Contains(res.Text, "лод") {
		t.Fatalf("boat not resolved via 'на': Text = %q", res.Text)
	}
}

// TestVisibilityGate verifies the stdlib visibility convention: once a game has
// populated `game.visibles`, every role argument a verb resolves must be present
// there (a `.parts`/inventory/distant item the player can currently see/touch);
// otherwise the game's `not_visible` hook answers the command. A verb carrying
// `.handle_not_visible: true` bypasses the gate.
func TestVisibilityGate(t *testing.T) {
	p := parser.New()
	grifetest.AddFiles(t, p, "../stdlib/stdru")
	src := `
game: *game
.visibles: [@stol, @box, @finger]

kitchen: room
.title: Кухня
.desc: Кухня.
.inv: [@stol, @wolf]

player: *player
.location: @kitchen
.parts: @finger

stol: predescribed
.name: стол

box: container
.name: коробка
.desc: Коробка.

finger: part
.name: палец

wolf: portable
.name: волк
.parts: @maw

maw: part
.name: пасть
.desc: Пасть.

osmotr: verb
.name: осмотреть
.template: @role_what
.do: what => { if what.describe { what.describe() } else { "x" } }

osmotr_always: verb
.name: выглядывать
.handle_not_visible: true
.template: @role_what
.do: what => { if what.describe { what.describe() } else { "x" } }
`
	if err := p.AddFile("g", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if _, _, err := OnCompile(st); err != nil {
		t.Fatalf("OnCompile: %v", err)
	}

	// A visible argument (an item in `game.visibles`) is addressed normally.
	if res := Step(st, "осмотреть коробку"); res.Err != nil {
		t.Fatalf("осмотреть коробку: %v", res.Err)
	} else if strings.Contains(res.Text, "не видишь") {
		t.Fatalf("visible box gated out: %q", res.Text)
	}

	// An item in `player.parts` that is also visible is addressable.
	if res := Step(st, "осмотреть палец"); res.Err != nil {
		t.Fatalf("осмотреть палец: %v", res.Err)
	} else if strings.Contains(res.Text, "не видишь") {
		t.Fatalf("visible part gated out: %q", res.Text)
	}

	// The wolf is addressable by name but absent from `game.visibles`: the verb
	// is not run, and the game's `not_visible` hook answers instead.
	res := Step(st, "осмотреть волка")
	if res.Err != nil {
		t.Fatalf("expected the not_visible hook to answer, got %v", res.Err)
	}
	if !strings.Contains(res.Text, "не видишь") {
		t.Fatalf("not_visible hook not fired for hidden wolf: %q", res.Text)
	}

	// A verb with `.handle_not_visible: true` bypasses the gate and runs.
	res = Step(st, "выглядывать волка")
	if res.Err != nil {
		t.Fatalf("выглядывать волка: %v", res.Err)
	}
	if strings.Contains(res.Text, "не видишь") {
		t.Fatalf("handle_not_visible verb must bypass the gate, got %q", res.Text)
	}
}

// TestReachabilityGate verifies the reachability convention layered on top of
// visibility: once a game has populated `game.reachables`, a role argument that
// is *visible* but not physically *reachable* (e.g. the distant sky, an abstract
// topic) is answered by the game's `not_reachable` hook rather than by running
// the verb. A role declaring `.omnireach: true` (such as `role_what_omnireach`)
// exempts its argument from the gate, so a verb like `look` can still describe
// the distant sky. See architecture-stdlib.md §8.10.
func TestReachabilityGate(t *testing.T) {
	p := parser.New()
	grifetest.AddFiles(t, p, "../stdlib/stdru")
	src := `
game: *game
.visibles: [@stol, @box, @moon]
.reachables: [@stol, @box]

player: *player
.location: @yard

yard: room
.title: Двор
.desc: Двор.
.inv: [@stol, @box]

stol: predescribed
.name: стол

box: container
.name: коробка
.desc: Коробка.

moon: distant
.name: луна
.desc: Голубое небо.

potrogat: verb
.name: потрогать
.template: @role_what
.do: what => { if what.desc { what.desc() } else { "x" } }

zrit: verb
.name: зрить
.template: @role_what_omnireach
.do: what => { if what.desc { what.desc() } else { "x" } }
`
	if err := p.AddFile("g", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if _, _, err := OnCompile(st); err != nil {
		t.Fatalf("OnCompile: %v", err)
	}

	// A reachable argument (present in `game.reachables`) is addressed normally.
	if res := Step(st, "потрогать коробку"); res.Err != nil {
		t.Fatalf("потрогать коробку: %v", res.Err)
	} else if strings.Contains(res.Text, "дотянуться") {
		t.Fatalf("reachable box gated out: %q", res.Text)
	}

	// The moon is visible but not reachable: a non-omnireach verb is not run, and
	// the game's `not_reachable` hook answers instead.
	res := Step(st, "потрогать луну")
	if res.Err != nil {
		t.Fatalf("expected the not_reachable hook to answer, got %v", res.Err)
	}
	if !strings.Contains(res.Text, "дотянуться") {
		t.Fatalf("not_reachable hook not fired for distant moon: %q", res.Text)
	}

	// An `.omnireach: true` role (role_what_omnireach) exempts its argument, so
	// `look`-like verbs can still describe the distant moon.
	res = Step(st, "зрить луну")
	if res.Err != nil {
		t.Fatalf("зрить луну: %v", res.Err)
	}
	if !strings.Contains(res.Text, "Голубое небо") {
		t.Fatalf("omnireach verb must bypass the reachability gate, got %q", res.Text)
	}
}

// TestBadNounRole checks that a command whose noun names a known object that
// fits no role's class (e.g. "положить палец в солнце", where `солнце` is a
// `distant`, not a surface/container) is answered by the game's `bad_noun_role`
// hook rather than `unknown_noun` — the object exists, it just fits no slot.
func TestBadNounRole(t *testing.T) {
	p := parser.New()
	grifetest.AddFiles(t, p, "../stdlib/stdru")
	src := `
game: *game
.visibles: [@finger, @sun]

player: *player
.location: @yard
.parts: @finger

yard: room
.title: Двор
.desc: Двор.
.inv: [@sun]

finger: part
.name: палец

sun: distant
.name: солнце
.desc: Солнце.

put_verb: verb
.name: положить
.template: @role_what @role_onto
.do: what, onto => { "положил" }
`
	if err := p.AddFile("g", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if _, _, err := OnCompile(st); err != nil {
		t.Fatalf("OnCompile: %v", err)
	}

	// A genuinely unknown noun still routes to `unknown_noun`.
	res := Step(st, "положить звезду в коробку")
	if res.Err != nil {
		t.Fatalf("положить звезду в коробку: %v", res.Err)
	}
	if !strings.Contains(res.Text, "Не знаю предмета") {
		t.Fatalf("unknown noun should use the unknown_noun hook, got %q", res.Text)
	}

	// `солнце` exists but is a `distant`, not a surface/container: the
	// `bad_noun_role` hook answers instead of `unknown_noun`.
	res = Step(st, "положить палец в солнце")
	if res.Err != nil {
		t.Fatalf("положить палец в солнце: %v", res.Err)
	}
	if !strings.Contains(strings.ToLower(res.Text), "солнце") {
		t.Fatalf("bad_noun_role reply should name the noun, got %q", res.Text)
	}
	if strings.Contains(res.Text, "Не знаю предмета") {
		t.Fatalf("known-but-unfitting noun must use bad_noun_role, not unknown_noun: %q", res.Text)
	}
	if !strings.Contains(res.Text, "не годится") {
		t.Fatalf("bad_noun_role hook text expected, got %q", res.Text)
	}
}
