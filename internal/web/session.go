// Package web hosts the shared, transport-agnostic core of the grife graphical
// front-ends: the game-session engine (one game, per-turn execution), the
// library index over a folder of released `.grifegm` games, and the static
// assets (the library table page + the player page) that both the HTTP server
// (`cmd/server`) and the native desktop client (`cmd/grife`, Wails) embed and
// drive. The transport surface is intentionally tiny — `SessionStore`/`Session`
// methods plus asset accessors — so the HTTP handlers and the Wails bindings are
// thin adapters over the same core (architecture-web.md §3, §6).
package web

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"

	"github.com/gremour/grife/executor"
	"github.com/gremour/grife/model"
)

// TurnBundle is what a client shows for one turn (game startup or one command
// line): the verb's output text with markup kept as `<b>/<i>`, any debug()
// lines, a rendered error line (empty when none), and whether the game ended.
// It mirrors the three streams of the console player split into one message
// (architecture-web.md §4), and is JSON-marshaled for the HTTP transport and
// bound directly over Wails for the desktop client.
type TurnBundle struct {
	Text  string   `json:"text"`
	Debug []string `json:"debug,omitempty"`
	Err   string   `json:"err,omitempty"`
	Exit  bool     `json:"exit"`
}

// Session is one player's live game. It owns its own model.State — the executor
// mutates that state on each turn, so a session must never be shared — and a
// mutex so one turn runs at a time. Two sessions hold independent states.
type Session struct {
	id    string
	name  string
	mu    sync.Mutex
	st    *model.State
	ended bool
}

// ID returns the session's opaque id.
func (s *Session) ID() string { return s.id }

// Name returns the game name (route id) the session was created for.
func (s *Session) Name() string { return s.name }

// State exposes the session's live model state. Callers must not mutate it
// outside a Start/Turn call; it is provided for inspection only.
func (s *Session) State() *model.State { return s.st }

// SessionStore keeps the in-memory sessions, keyed by an opaque id. A game
// session lives while its client is open; removing a session discards its
// state. There is no persistence and no cross-session shared state.
type SessionStore struct {
	mu       sync.RWMutex
	sessions map[string]*Session
}

// NewSessionStore returns an empty session store.
func NewSessionStore() *SessionStore {
	return &SessionStore{sessions: make(map[string]*Session)}
}

// Create registers a fresh session for the given game state and returns it.
func (store *SessionStore) Create(name string, st *model.State) *Session {
	s := &Session{id: newSessionID(), name: name, st: st}
	store.mu.Lock()
	store.sessions[s.id] = s
	store.mu.Unlock()
	return s
}

// Get returns the session with the given id, or nil when unknown.
func (store *SessionStore) Get(id string) *Session {
	store.mu.RLock()
	s := store.sessions[id]
	store.mu.RUnlock()
	return s
}

// Remove deletes a session. It is a no-op for an unknown id.
func (store *SessionStore) Remove(id string) {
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

// Start runs the game's on_start hook and returns the welcome bundle. It is
// called once when the session is created, before any command.
func (s *Session) Start() TurnBundle {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bundleFor(s, executor.Start(s.st))
}

// Turn executes one command line against the session, mirroring the console
// player's per-turn sequence (congrife.play): a reviewer comment is honoured
// (not sent to the executor), and each real (non-blank) turn snapshots the state
// for undo, runs before_turn, the command, and after_turn. It aggregates the
// parts of those results into a single bundle under the session's mutex. Once a
// turn has set Exit the game is over: later calls return an empty bundle (no
// further turn is executed), exactly as the console loop exits at the first Exit.
func (s *Session) Turn(line string) TurnBundle {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b TurnBundle
	if s.ended || isComment(line) {
		return b
	}
	verb := executor.ResolveVerb(s.st, firstWord(line))
	if strings.TrimSpace(line) != "" {
		if err := executor.SnapshotTurn(s.st); err != nil {
			b.addErr(renderErr(s, err))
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

// bundleFor converts one executor.Result into its presentation parts: debug
// lines, the output text (markup kept), and one rendered error line.
func bundleFor(s *Session, res *executor.Result) TurnBundle {
	var b TurnBundle
	if res == nil {
		return b
	}
	b.Debug = res.Debug
	b.Text = res.Text
	b.Exit = res.Exit
	if res.Err != nil {
		b.Err = renderErr(s, res.Err)
	}
	return b
}

// renderErr renders a command/runtime error Rust-style (source line + caret)
// when the state carries debug info, else as a plain one-line message — the
// same rendering the console player shows after its "[ERROR] " prefix.
func renderErr(s *Session, err error) string {
	return model.RenderError(err, s.st)
}

// add folds one bundle's parts into b (newline-separated).
func (b *TurnBundle) add(o TurnBundle) {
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

func (b *TurnBundle) addErr(line string) {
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
