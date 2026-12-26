package main

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"

	"github.com/gremour/grife/executor"
	"github.com/gremour/grife/model"
)

// turnBundle is what the web player shows for one command line (or for game
// startup): the verb's output text with markup kept as `<b>/<i>`, any debug()
// lines, a rendered error line (empty when none), and whether the game ended.
// It mirrors the three streams of the console player split into one transport
// message (architecture-web.md §4).
type turnBundle struct {
	Text  string   `json:"text"`
	Debug []string `json:"debug,omitempty"`
	Err   string   `json:"err,omitempty"`
	Exit  bool     `json:"exit"`
}

// session is one player's live game. It owns its own model.State — the executor
// mutates that state on each turn, so a session must never be shared — and a
// mutex so one turn runs at a time. Two sessions hold independent states.
// ended becomes true once a turn reports Exit (the `exit` builtin), mirroring
// the console player's loop which returns at the first Exit: afterwards further
// doTurn calls are a no-op.
type session struct {
	id    string
	name  string
	mu    sync.Mutex
	st    *model.State
	ended bool
}

// doTurn executes one command line against the session, mirroring the console
// player's per-turn sequence (congrife.play): a reviewer comment is honoured
// (not sent to the executor), and each real (non-blank) turn snapshots the state
// for undo, runs before_turn, the command, and after_turn. It aggregates the
// parts of those results into a single bundle under the session's mutex. Once a
// turn has set Exit the game is over: later calls return an empty bundle (no
// further turn is executed), exactly as the console loop exits at the first Exit.
func (s *session) doTurn(line string) turnBundle {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b turnBundle
	if s.ended || isComment(line) {
		return b
	}
	verb := executor.ResolveVerb(s.st, firstWord(line))
	if strings.TrimSpace(line) != "" {
		if err := executor.SnapshotTurn(s.st); err != nil {
			b.addErr(s.renderErr(err))
		}
	}
	b.add(bundleFor(s, executor.BeforeTurn(s.st, verb)))
	step := bundleFor(s, executor.Step(s.st, line))
	b.Exit = step.Exit
	b.add(step)
	b.add(bundleFor(s, executor.AfterTurn(s.st, verb)))
	s.ended = s.ended || step.Exit
	return b
}

// sessionStore keeps the in-memory sessions, keyed by an opaque id. A game
// session lives while its player page is open; removing a session discards its
// state. There is no persistence and no cross-session shared state.
type sessionStore struct {
	mu       sync.RWMutex
	sessions map[string]*session
}

func newSessionStore() *sessionStore {
	return &sessionStore{sessions: make(map[string]*session)}
}

func (store *sessionStore) create(name string, st *model.State) *session {
	s := &session{id: newSessionID(), name: name, st: st}
	store.mu.Lock()
	store.sessions[s.id] = s
	store.mu.Unlock()
	return s
}

func (store *sessionStore) get(id string) *session {
	store.mu.RLock()
	s := store.sessions[id]
	store.mu.RUnlock()
	return s
}

func (store *sessionStore) remove(id string) {
	store.mu.Lock()
	delete(store.sessions, id)
	store.mu.Unlock()
}

// newSessionID returns a random, unguessable session token.
func newSessionID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// startTurn runs the game's on_start hook and returns the welcome bundle. It is
// called once when the session is created, before any command.
func (s *session) startTurn() turnBundle {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bundleFor(s, executor.Start(s.st))
}

// bundleFor converts one executor.Result into its presentation parts: debug
// lines, the output text (markup kept), and one rendered error line.
func bundleFor(s *session, res *executor.Result) turnBundle {
	var b turnBundle
	if res == nil {
		return b
	}
	b.Debug = res.Debug
	b.Text = res.Text
	b.Exit = res.Exit
	if res.Err != nil {
		b.Err = s.renderErr(res.Err)
	}
	return b
}

// renderErr renders a command/runtime error Rust-style (source line + caret)
// when the state carries debug info, else as a plain one-line message — the
// same rendering the console player shows after its "[ERROR] " prefix.
func (s *session) renderErr(err error) string {
	return model.RenderError(err, s.st)
}

// add folds one bundle's parts into b (newline-separated).
func (b *turnBundle) add(o turnBundle) {
	if len(o.Debug) > 0 {
		b.Debug = append(b.Debug, o.Debug...)
	}
	if o.Text != "" {
		if b.Text != "" {
			b.Text += "\n"
		}
		b.Text += o.Text
	}
	if o.Err != "" {
		b.addErr(o.Err)
	}
	if o.Exit {
		b.Exit = true
	}
}

func (b *turnBundle) addErr(line string) {
	if b.Err != "" {
		b.Err += "\n"
	}
	b.Err += line
}

// isComment and firstWord mirror the console player: a line whose first
// non-whitespace character is ">" is a reviewer comment, never sent to the
// executor; the verb is the first whitespace-delimited word.
func isComment(line string) bool {
	return strings.HasPrefix(strings.TrimLeft(line, " \t"), ">")
}

func firstWord(line string) string {
	f := strings.Fields(line)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}
