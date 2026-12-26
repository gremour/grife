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
