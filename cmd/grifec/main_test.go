package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gremour/grife/executor"
	"github.com/gremour/grife/model"
	"github.com/gremour/grife/parser"
)

// gameAt writes a minimal game (with a `game` object inheriting `__game`) to a
// .grifegm-style path and returns the parsed state. The inheritor overrides the
// base metadata, so the manifest must reflect the inheritor, not the stdlib
// defaults.
func gameState(t *testing.T) string {
	t.Helper()
	src := `
__game:
.title: "Базовое"
.author: "база"
.extra: "default"

game: __game
.title: "Тестовая"
.author: "Gremour"
.extra: "e-mail: x@y.ru"

room:
kitchen: room
__player:
.location: @kitchen
`
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatal(err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	gamePath := filepath.Join(dir, "game.grifegm")
	if err := writeManifest(gamePath, st); err != nil {
		t.Fatal(err)
	}
	return gamePath
}

func TestWriteManifest(t *testing.T) {
	gamePath := gameState(t)
	want := filepath.Join(filepath.Dir(gamePath), "game.json")
	data, err := os.ReadFile(want)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	got := string(data)
	for _, sub := range []string{"Тестовая", "Gremour", "x@y.ru", `"title"`, `"author"`, `"extra"`} {
		if !contains(got, sub) {
			t.Errorf("manifest missing %q in:\n%s", sub, got)
		}
	}
	// The inheritor's overrides must win over the base __game's defaults.
	for _, sub := range []string{"Базовое", "база", "default"} {
		if contains(got, sub) {
			t.Errorf("manifest must use the inheritor's values, got the base default %q in:\n%s", sub, got)
		}
	}
}

func TestWriteManifestMissingGame(t *testing.T) {
	src := `
room:
kitchen: room
__player:
.location: @kitchen
`
	p := parser.New()
	if err := p.AddFile("t", []byte(src)); err != nil {
		t.Fatal(err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatal(err)
	}
	gamePath := filepath.Join(t.TempDir(), "g.grifegm")
	if err := writeManifest(gamePath, st); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(gamePath), "g.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	if got, w := string(data), `"title": ""`; !contains(got, w) {
		t.Errorf("empty game manifest = %q, want it to contain %q", got, w)
	}
}

func contains(s, sub string) bool { return len(s) >= len(sub) && indexOf(s, sub) >= 0 }

// requireGameRootState parses src and returns Finalize's state.
func requireGameRootState(t *testing.T, src string) *model.State {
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

// TestRequireGameRoot checks that grifec accepts a game with exactly one object
// inheriting `__game` and rejects zero or multiple inheritors.
func TestRequireGameRoot(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool // true => requireGameRoot should return nil
	}{
		{
			"exactly one inheritor",
			"__game:\n.turn: 0\ngame: __game\n__player:\n.location: @kitchen\nroom:\nkitchen: room",
			true,
		},
		{
			"no inheritor",
			"__game:\n.turn: 0\nroom:\nkitchen: room\n__player:\n.location: @kitchen",
			false,
		},
		{
			"two inheritors",
			"__game:\n.turn: 0\ngame: __game\ngame2: __game\nroom:\nkitchen: room\n__player:\n.location: @kitchen",
			false,
		},
		{
			"no __game at all",
			"room:\nkitchen: room\n__player:\n.location: @kitchen",
			false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := requireGameRootState(t, c.src)
			err := requireGameRoot(st)
			if c.want && err != nil {
				t.Fatalf("requireGameRoot errored: %v", err)
			}
			if !c.want && err == nil {
				t.Fatalf("requireGameRoot accepted a state with the wrong number of __game inheritors ")
			}
		})
	}
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// TestOnCompileFillsCaseForms checks that grifec's compile-time `on_compile`
// hook runs and that its state mutations survive into the state that is later
// serialized: an object missing its case forms gets them filled. (decline_ru is
// still a stub here, so a filled form equals the nominative name.)
func TestOnCompileFillsCaseForms(t *testing.T) {
	src := `
__game:
.on_compile: => {
    all = get_all_objects()
    for obj in all {
        if not obj.name or obj.inherits(__verb) { continue }
        if not obj.name_rod { obj.name_rod = decline_ru(obj.name, "rod") }
    }
}
game: __game
__verb:
room:
kitchen: room
.name: кухня
__player:
.location: @kitchen
`
	st := requireGameRootState(t, src)

	kitchen := st.Get("kitchen")
	if kitchen == nil {
		t.Fatal("kitchen not parsed")
	}
	if _, ok := st.Lookup(kitchen, "name_rod"); ok {
		t.Fatal("name_rod should be absent before on_compile runs")
	}

	if _, dbg, err := executor.OnCompile(st); err != nil {
		t.Fatalf("OnCompile: %v (debug: %v)", err, dbg)
	}

	v, ok := st.Lookup(kitchen, "name_rod")
	if !ok {
		t.Fatal("on_compile did not fill kitchen.name_rod")
	}
	if v.Kind != model.KindString || v.Str != "кухня" {
		t.Fatalf("kitchen.name_rod = %+v, want the stub declension \"кухня\"", v)
	}
}
