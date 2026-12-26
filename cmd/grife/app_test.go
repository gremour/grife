//go:build wails

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gremour/grife/executor"
	"github.com/gremour/grife/internal/grifetest"
	"github.com/gremour/grife/parser"
	"github.com/gremour/grife/serializer"
)

// makeExitGame builds the gob bytes of a playable game with the real stdlib. Its
// player starts at a room, so the stdlib's own `exit` verb ("выход") is
// available and terminates the session when invoked. run with `-tags wails`.
func makeExitGame(t *testing.T) []byte {
	t.Helper()
	p := parser.New()
	grifetest.AddFiles(t, p, "../../stdlib/stdru")
	if err := p.AddFile("game", []byte(`
startroom: room
player: *player
.location: @startroom
`)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("finalize: %v", err)
	}
	if _, _, err := executor.OnCompile(st); err != nil {
		t.Fatalf("OnCompile: %v", err)
	}
	b, err := serializer.Marshal(st)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

// TestAppBindings exercises the App binding surface (Library / Start / Turn /
// End) that the desktop front-end calls as window.go.main.App.*. It is the
// end-to-end equivalent of the server's session tests, over the same
// internal/web core, and doubles as proof the `wails` build works on a machine
// with the native toolchain.
func TestAppBindings(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "exitgame.grifegm"), makeExitGame(t), 0o644); err != nil {
		t.Fatal(err)
	}

	app := NewApp(dir)
	if len(app.Library()) != 1 || app.Library()[0].Name != "exitgame" {
		t.Fatalf("library = %+v, want one exitgame", app.Library())
	}

	// Start unknown game -> error.
	if _, err := app.Start("nope"); err == nil {
		t.Fatal("Start of an unknown game should error")
	}

	// Start the game: welcome bundle + a session id.
	resp, err := app.Start("exitgame")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if resp.Session == "" {
		t.Fatal("session id must be non-empty")
	}

	// An unknown verb yields the stdlib's "не понимаю глагол" message as output
	// text and does NOT end the game.
	turn := app.Turn(resp.Session, "watsisname")
	if turn.Text == "" || turn.Exit {
		t.Fatalf("unknown verb turn = %+v, want explanatory text and no exit", turn)
	}

	// The stdlib exit verb terminates the session.
	if turn := app.Turn(resp.Session, "выход"); !turn.Exit {
		t.Fatalf("exit turn should set Exit=true, got %+v", turn)
	}
	// After exit the session is terminal: further turns are empty no-ops.
	if turn := app.Turn(resp.Session, "осмотреться"); turn.Text != "" || turn.Err != "" || turn.Exit {
		t.Fatalf("turn after exit should be an empty no-op, got %+v", turn)
	}

	// An unknown (dropped/cleaned-up) session errors rather than panicking.
	if turn := app.Turn("deadbeef", "x"); turn.Err == "" {
		t.Fatalf("turn on an unknown session should report an error")
	}

	// End cleans the session up; the underlying store no longer holds it.
	app.End(resp.Session)
	if turn := app.Turn(resp.Session, "x"); turn.Err == "" {
		t.Fatalf("turn after End should report an unknown session")
	}
}

// TestAppEmptyLibrary mirrors the server's missing-folder policy: an absent
// games folder yields an empty library, not a fatal error.
func TestAppEmptyLibrary(t *testing.T) {
	dir := t.TempDir()
	os.RemoveAll(dir)
	app := NewApp(dir)
	if len(app.Library()) != 0 {
		t.Fatalf("empty library should have 0 games, got %d", len(app.Library()))
	}
}

// TestAppFolderPicker exercises the in-app folder picker bindings (ListDir /
// SetLibrary / LibraryDir): the front-end browses subdirectories, then points
// the player at a new folder and the library reloads from it.
func TestAppFolderPicker(t *testing.T) {
	root := t.TempDir()
	// A nested folder holding one game, plus an empty sibling we start from.
	empty := filepath.Join(root, "emptydir")
	if err := os.MkdirAll(filepath.Join(root, "games", "sunday_theme"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "games", "exitgame.grifegm"), makeExitGame(t), 0o644); err != nil {
		t.Fatal(err)
	}

	app := NewApp(empty)
	if app.LibraryDir() != empty {
		t.Fatalf("LibraryDir = %q, want %q", app.LibraryDir(), empty)
	}
	if len(app.Library()) != 0 {
		t.Fatalf("starting from an empty folder should list no games")
	}

	// Browse from the empty folder: parent must be the temp root, and the root
	// must contain the `games` subdirectory.
	up, err := app.ListDir(empty)
	if err != nil {
		t.Fatalf("ListDir(empty): %v", err)
	}
	if up.Parent == "" || up.Parent == up.Path {
		t.Fatalf("ListDir(%q) parent = %q, want a real parent", empty, up.Parent)
	}
	rootListing, err := app.ListDir(up.Parent)
	if err != nil {
		t.Fatalf("ListDir(parent): %v", err)
	}
	if !containsDir(rootListing, "games") {
		t.Fatalf("root listing %+v should contain the games folder", rootListing.Dirs)
	}

	// Point the player at the games folder: the library now has the game.
	games := filepath.Join(root, "games")
	if got := app.SetLibrary(games); len(got) != 1 || got[0].Name != "exitgame" {
		t.Fatalf("SetLibrary(%q) = %+v, want one exitgame", games, got)
	}
	if app.LibraryDir() != games {
		t.Fatalf("LibraryDir after SetLibrary = %q, want %q", app.LibraryDir(), games)
	}
	// Start resolves against the new folder.
	if resp, err := app.Start("exitgame"); err != nil || resp.Session == "" {
		t.Fatalf("Start after SetLibrary: resp=%+v err=%v", resp, err)
	}

	// Listing a bogus path errors rather than panics.
	if _, err := app.ListDir(filepath.Join(root, "does-not-exist")); err == nil {
		t.Fatal("ListDir of a missing path should error")
	}
}

// TestAppI18nCatalog checks the desktop front-end's language catalog binding:
// both languages are available, defaulting to English, and strings resolve.
func TestAppI18nCatalog(t *testing.T) {
	app := NewApp(t.TempDir())
	c := app.I18nCatalog()
	if c.Default != "en" {
		t.Fatalf("default = %q, want en", c.Default)
	}
	if len(c.Languages) != 2 {
		t.Fatalf("languages = %d, want 2", len(c.Languages))
	}
	if got := c.Dicts["en"]["lib.view.title"]; got != "game library" {
		t.Fatalf("en lib.view.title = %v", got)
	}
	if got := c.Dicts["ru"]["lib.view.title"]; got != "библиотека игр" {
		t.Fatalf("ru lib.view.title = %v", got)
	}
}

func containsDir(l DirListing, name string) bool {
	for _, d := range l.Dirs {
		if d.Name == name {
			return true
		}
	}
	return false
}
