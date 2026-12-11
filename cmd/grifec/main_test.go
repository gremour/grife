package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gremour/grife/parser"
)

// gameAt writes a minimal game (with a __game object) to a .grifegm-style path
// and returns the parsed state.
func gameState(t *testing.T) string {
	t.Helper()
	src := `
__game:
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

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
