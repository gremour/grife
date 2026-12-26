package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gremour/grife/executor"
	"github.com/gremour/grife/model"
	"github.com/gremour/grife/parser"
)

// TestCollectSources checks that collectSources expands a directory argument
// into its `.grife` files (sorted, non-recursive), keeps plain file arguments
// as-is, and ignores non-.grife entries and nested directories.
func TestCollectSources(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("b.grife", "")
	write("a.grife", "")
	write("notes.txt", "")
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "nested.grife"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := collectSources([]string{dir})
	if err != nil {
		t.Fatalf("collectSources: %v", err)
	}
	// Only the directory's own .grife files, sorted by filename.
	want := []string{filepath.Join(dir, "a.grife"), filepath.Join(dir, "b.grife")}
	if !equalStrings(got, want) {
		t.Fatalf("collectSources(dir) = %v, want %v", got, want)
	}

	// A plain file argument is passed through untouched.
	plain := write("single.grife", "")
	got, err = collectSources([]string{plain})
	if err != nil {
		t.Fatalf("collectSources(file): %v", err)
	}
	if !equalStrings(got, []string{plain}) {
		t.Fatalf("collectSources(file) = %v, want [%v]", got, plain)
	}

	// A missing path is an error.
	if _, err := collectSources([]string{filepath.Join(dir, "nope")}); err == nil {
		t.Fatal("collectSources of a missing path should error")
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// gameAt writes a minimal game (with a `game` object inheriting `*game`) to a
// .grifegm-style path and returns the parsed state. The inheritor overrides the
// base metadata, so the manifest must reflect the inheritor, not the stdlib
// defaults.
func gameState(t *testing.T) string {
	t.Helper()
	src := `
*game:
.title: "Базовое"
.author: "база"
.extra: "default"

game: *game
.title: "Тестовая"
.author: "Gremour"
.extra: "e-mail: x@y.ru"

room:
kitchen: room
*player:
player: *player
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
	// The inheritor's overrides must win over the base *game's defaults.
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
*player:
player: *player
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

// checkSingletonsState parses src and returns Finalize's state.
func checkSingletonsState(t *testing.T, src string) *model.State {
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

// TestCheckSingletons checks that grifec accepts a game with exactly one direct
// inheritor of every singleton base (`*game`, `*player`), named after the base,
// and rejects zero or multiple inheritors as well as a wrongly-named one.
func TestCheckSingletons(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool // true => checkSingletons should return nil
	}{
		{
			"valid game",
			"*game:\n.turn: 0\ngame: *game\n*player:\nplayer: *player\n.location: @kitchen\nroom:\nkitchen: room",
			true,
		},
		{
			"no game inheritor",
			"*game:\n.turn: 0\nroom:\nkitchen: room",
			false,
		},
		{
			"no player inheritor",
			"*game:\n.turn: 0\ngame: *game\n*player:\nroom:\nkitchen: room",
			false,
		},
		{
			"two game inheritors",
			"*game:\n.turn: 0\ngame: *game\ngame2: *game\n*player:\nplayer: *player\n.location: @kitchen\nroom:\nkitchen: room",
			false,
		},
		{
			"wrongly-named player inheritor",
			"*game:\n.turn: 0\ngame: *game\n*player:\nhero: *player\n.location: @kitchen\nroom:\nkitchen: room",
			false,
		},
		{
			"no singleton bases at all",
			"room:\nkitchen: room",
			true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := checkSingletonsState(t, c.src)
			err := checkSingletons(st)
			if c.want && err != nil {
				t.Fatalf("checkSingletons errored: %v", err)
			}
			if !c.want && err == nil {
				t.Fatalf("checkSingletons accepted a state it should reject: %s", c.name)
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
// serialized: an object missing its case forms gets them filled.
func TestOnCompileFillsCaseForms(t *testing.T) {
	src := `
*game:
.on_compile: => {
    all = get_all_objects()
    for obj in all {
        if not obj.name or obj.inherits(verb) { continue }
        if not obj.name_rod { obj.name_rod = decline_ru(obj.name, "rod") }
    }
}
game: *game
verb:
room:
kitchen: room
.name: кухня
*player:
player: *player
.location: @kitchen
`
	st := checkSingletonsState(t, src)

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
	// "кухня" (feminine, guessed) declines to the genitive "кухни".
	if v.Kind != model.KindString || v.Str != "кухни" {
		t.Fatalf("kitchen.name_rod = %+v, want the declension \"кухни\"", v)
	}
}

// versionState parses a game whose `game.version` is set to ver, returning the
// state and the parsed game object.
func versionState(t *testing.T, ver string) (*model.State, *model.Object) {
	t.Helper()
	src := "*game:\n.version: v0.0.1\ngame: *game\n.version: " + ver + "\n*player:\nplayer: *player\n.location: @kitchen\nroom:\nkitchen: room"
	st := checkSingletonsState(t, src)
	return st, st.Get("game")
}

func TestValidateVersion(t *testing.T) {
	valid := []string{"v0.0.1", "v2.15.0", "2.15.0", "v1.2.3-rc.1", "v1.2.3+build.5", "v1.2.3-alpha+meta"}
	for _, ver := range valid {
		st, _ := versionState(t, ver)
		if err := validateVersion(st); err != nil {
			t.Errorf("validateVersion(%q) errored: %v", ver, err)
		}
	}
	invalid := []string{"banana", "v2", "v2.15", "2.15", "v2.15.0.1", "v a.b.c", "v1.2.3!!", "latest"}
	for _, ver := range invalid {
		st, _ := versionState(t, ver)
		if err := validateVersion(st); err == nil {
			t.Errorf("validateVersion(%q) accepted an invalid SemVer", ver)
		}
	}
}

func TestStampCompiled(t *testing.T) {
	st, game := versionState(t, "v1.0.0")
	stampCompiled(st, "dev")
	v, ok := st.Lookup(game, "compiled")
	if !ok || v.Kind != model.KindString || v.Str != "dev" {
		t.Fatalf("game.compiled after stamp = %+v, want \"dev\"", v)
	}
	// Ensure it lands in the manifest as plain JSON.
	m, err := readManifest(st)
	if err != nil {
		t.Fatalf("readManifest: %v", err)
	}
	if m.Compiled != "dev" {
		t.Fatalf("manifest.compiled = %q, want \"dev\"", m.Compiled)
	}
}

func TestReadManifestFields(t *testing.T) {
	src := `
*game:
.title: "Базовое"
.supra: "unsupported"
game: *game
.title: "Тестовая"
.author: "Gremour"
.desc: "Описание игры"
.lang: ru
.tags: [demo, puzzle]
.version: v2.15.0
.compiled: dev
room:
kitchen: room
*player:
player: *player
.location: @kitchen
`
	st := checkSingletonsState(t, src)
	m, err := readManifest(st)
	if err != nil {
		t.Fatalf("readManifest: %v", err)
	}
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"title", m.Title, "Тестовая"},
		{"author", m.Author, "Gremour"},
		{"desc", m.Desc, "Описание игры"},
		{"lang", m.Lang, "ru"},
		{"version", m.Version, "v2.15.0"},
		{"compiled", m.Compiled, "dev"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("manifest.%s = %q, want %q", c.name, c.got, c.want)
		}
	}
	if len(m.Tags) != 2 || m.Tags[0] != "demo" || m.Tags[1] != "puzzle" {
		t.Fatalf("manifest.tags = %v, want [demo puzzle]", m.Tags)
	}
}
