//go:build wails

package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gremour/grife/i18n"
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

// I18nCatalog returns the full translation catalog (all languages) so the
// desktop front-end can switch language client-side, mirroring the web
// player's /api/i18n.json endpoint.
func (a *App) I18nCatalog() *i18n.Catalog { return i18n.All() }

// DirEntry describes one subdirectory offered by the in-app folder picker.
type DirEntry struct {
	Path string `json:"path"` // absolute path of the subdirectory
	Name string `json:"name"` // base name, for display
}

// DirListing is the result of ListDir: the normalised folder that was listed,
// its parent ("" at the filesystem root), and the immediate subdirectories.
type DirListing struct {
	Path   string     `json:"path"`
	Parent string     `json:"parent"`
	Dirs   []DirEntry `json:"dirs"`
}

// LibraryDir returns the absolute games folder currently in use; the front-end
// shows it on the library page and uses it as the folder picker's start point.
func (a *App) LibraryDir() string { return a.dir }

// ListDir lists the immediate subdirectories of path for the in-app folder
// picker (architecture-web.md §6): a small filesystem browser rendered as an
// HTML page, so no OS/native dialog is needed. Read errors (a missing or
// unreadable path) are returned so the front-end can show them. Dirs is never
// nil so the JSON is [] rather than null.
func (a *App) ListDir(path string) (DirListing, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return DirListing{}, err
	}
	abs = filepath.Clean(abs)
	entries, err := os.ReadDir(abs)
	if err != nil {
		return DirListing{}, fmt.Errorf("read %q: %w", abs, err)
	}
	var dirs []DirEntry
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dirs = append(dirs, DirEntry{Path: filepath.Join(abs, e.Name()), Name: e.Name()})
	}
	if dirs == nil {
		dirs = []DirEntry{}
	}
	sort.Slice(dirs, func(i, j int) bool {
		return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name)
	})
	parent := filepath.Dir(abs)
	if parent == abs {
		parent = "" // filesystem root
	}
	return DirListing{Path: abs, Parent: parent, Dirs: dirs}, nil
}

// SetLibrary points the player at a new games folder: it becomes the library
// root and the index is reloaded from it. Returns the reloaded library for the
// front-end to re-render (an empty slice when the folder cannot be loaded).
// Subsequent Start calls resolve games against this new folder.
func (a *App) SetLibrary(dir string) []web.Game {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	a.dir = dir
	a.games, _ = web.LoadLibrary(dir)
	if a.games == nil {
		a.games = []web.Game{} // JSON: render an empty table, not null
	}
	return a.games
}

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
