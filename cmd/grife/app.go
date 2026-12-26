//go:build wails

package main

import (
	"log"
	"path/filepath"

	"github.com/gremour/grife/internal/web"
)

// StartResp is what the desktop front-end receives when it launches a game: the
// new session id plus the welcome (startup) turn bundle.
type StartResp struct {
	Session string         `json:"session"`
	Turn    web.TurnBundle `json:"turn"`
}

// App is the object the Wails desktop front-end talks to. It is a thin adapter
// over the shared web core (internal/web): it owns a session store and a loaded
// library, and its exported methods are exposed to the front-end as
// `window.go.main.App.*` bindings (architecture-web.md §6). No game/session
// logic lives here — it all lives in internal/web.
type App struct {
	dir   string
	games []web.Game
	store *web.SessionStore
}

// NewApp builds the binding root for the given games folder, loading the
// library index.
func NewApp(dir string) *App {
	games, err := web.LoadLibrary(dir)
	if err != nil {
		// A missing games folder is common on dev machines (the default path
		// won't exist locally), so it is logged as a warning and the library
		// served empty rather than refusing to start — the same policy as the
		// HTTP server's newApp.
		log.Printf("warning: games folder: %v (running with an empty library)", err)
		games = nil
	}
	return &App{dir: dir, games: games, store: web.NewSessionStore()}
}

// Library returns the games available to play, for the desktop picker UI.
func (a *App) Library() []web.Game { return a.games }

// Start launches a game: it loads and validates the `<name>.grifegm`, registers
// a fresh session and returns its id together with the startup bundle.
func (a *App) Start(name string) (StartResp, error) {
	st, err := web.LoadGame(filepath.Join(a.dir, name+".grifegm"))
	if err != nil {
		return StartResp{}, err
	}
	s := a.store.Create(name, st)
	return StartResp{Session: s.ID(), Turn: s.Start()}, nil
}

// Turn runs one command against a live session and returns its result bundle.
func (a *App) Turn(id, command string) web.TurnBundle {
	s := a.store.Get(id)
	if s == nil {
		return web.TurnBundle{Err: "unknown session"}
	}
	return s.Turn(command)
}

// End discards a finished session (cleanup when the player leaves a game).
func (a *App) End(id string) { a.store.Remove(id) }
