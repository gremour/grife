package web

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gremour/grife/executor"
	"github.com/gremour/grife/internal/grifetest"
	"github.com/gremour/grife/parser"
	"github.com/gremour/grife/serializer"
)

// makeExitGame builds gob bytes of a playable game with the real stdlib. Its
// player starts at a room, so the stdlib's own `exit` verb ("выход") is
// available and terminates the session when invoked.
func makeExitGame(t *testing.T) []byte {
	t.Helper()
	p := parser.New()
	grifetest.AddFiles(t, p, "../../stdlib/stdru")
	if err := p.AddFile("game", []byte(`
startroom: room
player: *player
.location: @startroom
`)); err != nil {
		t.Fatalf("AddFile exit game: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("finalize exit game: %v", err)
	}
	if _, _, err := executor.OnCompile(st); err != nil {
		t.Fatalf("OnCompile exit game: %v", err)
	}
	b, err := serializer.Marshal(st)
	if err != nil {
		t.Fatalf("marshal exit game: %v", err)
	}
	return b
}

// loadGameFromDir writes a serialized game into a temp dir as <name>.grifegm.
func loadGameFromDir(t *testing.T, dir, name string, b []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name+".grifegm"), b, 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestSessionUnknownVerb(t *testing.T) {
	// The minimal makeGame has no verbs, so any command yields a rendered
	// unknown-verb error and does not exit.
	st, err := serializer.Unmarshal(makeGame(t, "Alpha", "Alice", nil))
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	store := NewSessionStore()
	s := store.Create("alpha", st)
	turn := s.Turn("watsisname")
	if turn.Err == "" {
		t.Fatalf("unknown verb should produce an error, got %+v", turn)
	}
	if turn.Exit {
		t.Fatalf("unknown verb must not exit the game")
	}
	if s.ID() == "" {
		t.Fatal("session id must be non-empty")
	}
	if got := store.Get(s.ID()); got != s {
		t.Fatalf("store.Get(id) != created session")
	}
	store.Remove(s.ID())
	if store.Get(s.ID()) != nil {
		t.Fatalf("session still present after Remove")
	}
}

func TestSessionCommentAndBlank(t *testing.T) {
	st, err := serializer.Unmarshal(makeGame(t, "Alpha", "Alice", nil))
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	s := NewSessionStore().Create("alpha", st)

	// A reviewer comment is never sent to the executor and yields an empty turn.
	if turn := s.Turn("> a reviewer note"); turn.Text != "" || turn.Err != "" {
		t.Fatalf("comment turn should be empty, got %+v", turn)
	}
	// A blank command must not error (executor treats it as a no-op turn).
	if turn := s.Turn("  "); turn.Err != "" {
		t.Fatalf("blank turn produced an error: %+v", turn)
	}
}

func TestSessionExitIsTerminal(t *testing.T) {
	dir := t.TempDir()
	loadGameFromDir(t, dir, "exitgame", makeExitGame(t))
	st, err := LoadGame(filepath.Join(dir, "exitgame.grifegm"))
	if err != nil {
		t.Fatalf("LoadGame: %v", err)
	}
	s := NewSessionStore().Create("exitgame", st)

	if turn := s.Turn("выход"); !turn.Exit {
		t.Fatalf("verb calling exit should set Exit=true, got %+v", turn)
	}
	// After Exit the session is terminal: a later turn is an empty no-op.
	if turn := s.Turn("осмотреться"); turn.Text != "" || turn.Err != "" || turn.Exit {
		t.Fatalf("turn after exit should be an empty no-op, got %+v", turn)
	}
}

func TestTwoSessionsIndependent(t *testing.T) {
	st1, err := serializer.Unmarshal(makeGame(t, "Alpha", "Alice", nil))
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	store := NewSessionStore()
	a := store.Create("alpha", st1)
	st2, err := serializer.Unmarshal(makeGame(t, "Alpha", "Alice", nil))
	if err != nil {
		t.Fatalf("unmarshal (2): %v", err)
	}
	b := store.Create("alpha", st2) // independent state per session
	if a.ID() == b.ID() {
		t.Fatal("two created sessions must have distinct ids")
	}
	if a.State() == b.State() {
		t.Fatal("two sessions must hold independent states")
	}
}
