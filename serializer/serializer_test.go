package serializer

import (
	"testing"

	"github.com/gremour/grife/internal/grifetest"
	"github.com/gremour/grife/interpreter"
	"github.com/gremour/grife/model"
	"github.com/gremour/grife/parser"
)

// loadGame parses the Russian stdlib plus the sample game into a State.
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

// TestRoundTrip proves a State survives Marshal→Unmarshal intact: data (the
// player.location reference), object/function collections, and the parsed
// code-layer AST (so a `go.do(east)` call still evaluates after decoding).
func TestRoundTrip(t *testing.T) {
	st := loadGame(t)

	data, err := Marshal(st)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	back, err := Unmarshal(data)
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	// The reference payload must round-trip.
	player := back.Get("player")
	if player == nil {
		t.Fatal("decoded state has no player")
	}
	loc, ok := back.Lookup(player, "location")
	if !ok || loc.Kind != model.KindRef || loc.Ref != "kitchen" {
		t.Fatalf("decoded player.location = %+v, want ref to kitchen", loc)
	}

	// Function/object collections must survive.
	if back.Get("kitchen") == nil || back.Get("east") == nil {
		t.Fatalf("decoded state missing objects")
	}
	if back.Functions()["move_player"] == nil {
		t.Fatalf("decoded state missing the move_player function")
	}

	// The code-layer AST must survive: run a move against the decoded state and
	// expect the cellar description, which requires interpreter bodies for
	// go.do, move_player and room.describe to decode correctly.
	prog, err := parser.ParseProgram(`go.do(east)`, model.Pos{File: "t", Line: 1, Col: 1})
	if err != nil {
		t.Fatalf("ParseProgram: %v", err)
	}
	val, _, _, err := interpreter.Evaluate(back, nil, prog, false)
	if err != nil {
		t.Fatalf("Evaluate on decoded state: %v", err)
	}
	want := "<b>Погреб кухни</b>\nЗдесь сыро и прохладно.\nЗдесь пусто\n<i>Выходы: запад</i>"
	if val.Str != want {
		t.Fatalf("Evaluated = %q, want %q", val.Str, want)
	}
}

// TestRoundTripEmpty covers the degenerate empty state, which must encode and
// decode without error and reproduce no objects/functions.
func TestRoundTripEmpty(t *testing.T) {
	data, err := Marshal(model.NewState())
	if err != nil {
		t.Fatalf("Marshal empty: %v", err)
	}
	back, err := Unmarshal(data)
	if err != nil {
		t.Fatalf("Unmarshal empty: %v", err)
	}
	if len(back.Objects()) != 0 || len(back.Functions()) != 0 {
		t.Fatalf("expected empty decoded state, got %d objects, %d functions", len(back.Objects()), len(back.Functions()))
	}
}

// TestRoundTripTemplateBase checks that a declarative KindTemplate field — whose
// Base points back at its declaring object, making the graph cyclic — survives
// Marshal→Unmarshal with its Base restored. Before the serializer broke the
// cycle on the wire, encoding such a state overflowed gob. The intro template
// reads `.title` relative to its owner, so the restored Base is observable.
func TestRoundTripTemplateBase(t *testing.T) {
	src := `
*game:
.title: "база"
.intro: {
    "<b>{.title}</b>\nАвтор"
}

game: *game
.title: "Игра"

room:
kitchen: room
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

	data, err := Marshal(st)
	if err != nil {
		t.Fatalf("Marshal (cyclic Base) overflowed/errored: %v", err)
	}
	back, err := Unmarshal(data)
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	// The template's owner (game, the inheritor) must be restored so `.title`
	// resolves to the inheritor, not the base.
	game := back.Get("game")
	if game == nil {
		t.Fatal("decoded state has no game object")
	}
	prog, err := parser.ParseProgram(`game.intro`, model.Pos{File: "t", Line: 1, Col: 1})
	if err != nil {
		t.Fatalf("ParseProgram: %v", err)
	}
	val, _, _, err := interpreter.Evaluate(back, nil, prog, true)
	if err != nil {
		t.Fatalf("Evaluate game.intro: %v", err)
	}
	if val.Str != "<b>Игра</b>\nАвтор" {
		t.Fatalf("game.intro on decoded state = %q, want the inheritor's title", val.Str)
	}
}

// TestRoundTripOverrideShadow proves the override shadow (and its parsed `=>`
// body) survives Marshal→Unmarshal with its Base restored. This exercises the
// serializer's Shadow-aware Base cycle break: a shadow holding a templated or
// function value must round-trip like a live field.
func TestRoundTripOverrideShadow(t *testing.T) {
	src := `
*verb:
.do: what => "fallback:" + what
take: *verb
.do: what => "orig:" + what
!take.do: what => "new:" + super()
`
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	data, err := Marshal(st)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	back, err := Unmarshal(data)
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	take := back.Get("take")
	if take == nil {
		t.Fatal("decoded state has no take object")
	}
	// The override field and its shadow both survived.
	if _, ok := take.Fields["do"]; !ok {
		t.Fatal("decoded take lost its overridden .do field")
	}
	sh, ok := take.Shadow["do"]
	if !ok {
		t.Fatal("decoded take lost its override shadow")
	}
	if sh.Fn.BodyAst == nil {
		t.Fatal("decoded shadow's function body was not parsed back")
	}

	// A super() through the shadow still works after the round trip.
	prog, err := parser.ParseProgram(`take.do("x")`, model.Pos{File: "t", Line: 1, Col: 1})
	if err != nil {
		t.Fatalf("ParseProgram: %v", err)
	}
	val, _, _, err := interpreter.Evaluate(back, nil, prog, false)
	if err != nil {
		t.Fatalf("Evaluate take.do: %v", err)
	}
	if val.Str != "new:orig:x" {
		t.Fatalf("take.do on decoded state = %q, want \"new:orig:x\"", val.Str)
	}
}

// TestRoundTripDynamicObjects proves that objects created at runtime
// (`object`, `clone`) — registered in ObjectMap under generated IDs — survive
// Marshal→Unmarshal, and that new ID allocation after decoding does not collide
// with them.
func TestRoundTripDynamicObjects(t *testing.T) {
	src := "item:\n.movable: true\nammo: item\n.title: \"патрон\"\n"
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	// Create one clone and one bare object.
	prog, err := parser.ParseProgram(`clone(ammo)`+"\n"+`object`, model.Pos{File: "t", Line: 1, Col: 1})
	if err != nil {
		t.Fatalf("ParseProgram: %v", err)
	}
	if _, _, _, err := interpreter.Evaluate(st, nil, prog, false); err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if st.Get("ammo1") == nil {
		t.Fatalf("create: no ammo1 instance in state")
	}
	if st.Get("object1") == nil {
		t.Fatalf("create: no object1 instance in state")
	}

	data, err := Marshal(st)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	back, err := Unmarshal(data)
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	// The runtime objects and their data survive.
	inst := back.Get("ammo1")
	if inst == nil {
		t.Fatal("decoded state missing ammo1")
	}
	if len(inst.Parents) != 1 || inst.Parents[0] != "item" {
		t.Fatalf("decoded ammo1 Parents = %v, want [item]", inst.Parents)
	}
	if back.Get("object1") == nil {
		t.Fatal("decoded state missing object1")
	}

	// New instances decode-aware: next-free-N leaves room beyond existing ones.
	prog2, err := parser.ParseProgram(`clone(ammo)`, model.Pos{File: "t", Line: 1, Col: 1})
	if err != nil {
		t.Fatalf("ParseProgram: %v", err)
	}
	val, _, _, err := interpreter.Evaluate(back, nil, prog2, false)
	if err != nil {
		t.Fatalf("Evaluate on decoded state: %v", err)
	}
	if val.Ref != "ammo2" {
		t.Fatalf("fresh clone ID = %q, want ammo2 (decoded ammo1 still present)", val.Ref)
	}
}

// TestRoundTripConstants ensures named constants survive a serialize round-trip
// and remain resolvable by name afterwards.
func TestRoundTripConstants(t *testing.T) {
	src := "VIN = vin\nLEVEL = 3\nroom:\n.name: комната\n"
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if st.Constants()["VIN"] == nil {
		t.Fatal("state missing constant VIN")
	}

	data, err := Marshal(st)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	back, err := Unmarshal(data)
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	c := back.Constants()["VIN"]
	if c == nil || c.Kind != model.KindString || c.Str != "vin" {
		t.Fatalf("decoded VIN = %+v, want string \"vin\"", c)
	}
	// The constant still resolves in code on the decoded state.
	prog, err := parser.ParseProgram(`VIN`, model.Pos{File: "t", Line: 1, Col: 1})
	if err != nil {
		t.Fatalf("ParseProgram: %v", err)
	}
	val, _, _, err := interpreter.Evaluate(back, nil, prog, true)
	if err != nil || val.Kind != model.KindString || val.Str != "vin" {
		t.Fatalf("Evaluate constant on decoded state = %v, err=%v", val, err)
	}
}

// TestMarshalSnapshotDropsHistory proves the two encode paths differ exactly on
// the turn history: a full save keeps it, an undo pre-image drops it, and
// MarshalSnapshot is a no-op on the live state either way.
func TestMarshalSnapshotDropsHistory(t *testing.T) {
	st := loadGame(t)
	st.History = model.NewTurnHistory(5)
	for i := 0; i < 3; i++ {
		st.History.Push([]byte{'s' + byte(i)})
	}

	// Full save: history round-trips.
	full, err := Marshal(st)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	back, err := Unmarshal(full)
	if err != nil {
		t.Fatalf("Unmarshal(full): %v", err)
	}
	if back.History == nil || len(back.History.Stack) != 3 {
		t.Fatalf("full save History = %+v, want the 3 stacked snapshots", back.History)
	}

	// Undo pre-image: history is left out, and the live state keeps its stack.
	snap, err := MarshalSnapshot(st)
	if err != nil {
		t.Fatalf("MarshalSnapshot: %v", err)
	}
	pre, err := Unmarshal(snap)
	if err != nil {
		t.Fatalf("Unmarshal(snapshot): %v", err)
	}
	if pre.History != nil {
		t.Fatalf("undo pre-image must not carry the turn history, got %+v", pre.History)
	}
	if st.History == nil || len(st.History.Stack) != 3 {
		t.Fatal("MarshalSnapshot must be a no-op on st: live history preserved")
	}
}

// TestSnapshotStackDoesNotSelfCapture feeds a growing history through
// MarshalSnapshot and asserts each pre-image stays the size of a plain game. If
// a snapshot captured the stack that already held its predecessors, its size
// would grow with N instead of staying constant — the recursion the +1 history
// sizing and MarshalSnapshot exist to prevent.
func TestSnapshotStackDoesNotSelfCapture(t *testing.T) {
	st := loadGame(t)
	st.History = model.NewTurnHistory(100)
	var first int
	for i := 0; i < 60; i++ {
		snap, err := MarshalSnapshot(st)
		if err != nil {
			t.Fatalf("MarshalSnapshot %d: %v", i, err)
		}
		if i == 0 {
			first = len(snap)
		}
		st.History.Push(snap)
		if len(snap) > first*2 {
			t.Fatalf("snapshot %d is %dB vs first %dB: a pre-image must not grow with history",
				i, len(snap), first)
		}
	}
	if st.History.Limit != 100 || len(st.History.Stack) != 60 {
		t.Fatalf("unexpected history after the run: limit=%d stack=%d", st.History.Limit, len(st.History.Stack))
	}
}
