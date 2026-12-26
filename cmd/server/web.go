package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gremour/grife/i18n"
	"github.com/gremour/grife/internal/web"
)

// This file is the HTTP transport adapter for the shared web core
// (internal/web). All game/session/library logic lives in that package; here we
// only bind it to net/http routes and JSON/HTML rendering (architecture-web.md
// §4.2). The native desktop client (cmd/grife) drives the same core over Wails
// bindings instead of HTTP.

func logf(format string, args ...any) { log.Printf(format, args...) }

// logRequests wraps m to log each request line (method, path, status, duration).
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		nr := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(nr, r)
		logf("%s %s -> %d (%s)", r.Method, r.URL.Path, nr.status, time.Since(start).Round(time.Millisecond))
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// library is the server's mutable collection of games. It owns the games folder
// and guards both the in-memory index and (via the mutex) concurrent uploads, so
// the library can grow at runtime without a server restart.
type library struct {
	dir   string
	mu    sync.Mutex
	games []web.Game
}

// loadLibrary scans dir into a library. A missing folder is common on dev
// machines (the default path won't exist locally), so it is logged as a warning
// and served empty rather than refusing to start.
func loadLibrary(dir string) *library {
	games, err := web.LoadLibrary(dir)
	if err != nil {
		logf("warning: games folder: %v (serving an empty library)", err)
		games = nil
	}
	return &library{dir: dir, games: games}
}

// list returns a snapshot of the current index (safe to read concurrently).
func (l *library) list() []web.Game {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.games
}

// upload validates and persists a game file into the library folder and, on
// success, refreshes the in-memory index. It returns the new library entry.
func (l *library) upload(filename string, data []byte) (web.Game, error) {
	game, err := web.SaveGame(l.dir, filename, data)
	if err != nil {
		return web.Game{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.games, _ = web.LoadLibrary(l.dir)
	return game, nil
}

// newApp loads the library, wires the routes and returns the mux plus the
// initial library index.
func newApp(dir string) (*http.ServeMux, []web.Game) {
	lib := loadLibrary(dir)
	store := web.NewSessionStore()
	mux := http.NewServeMux()
	mux.HandleFunc("/", indexHandler(lib))
	mux.HandleFunc("/api/games", gamesJSONHandler(lib))
	mux.HandleFunc("/api/i18n.json", i18nJSONHandler)
	mux.HandleFunc("/style.css", cssHandler)
	mux.HandleFunc("/player.js", playerJSHandler)
	mux.HandleFunc("/i18n.js", i18nJSHandler)
	mux.HandleFunc("/theme.js", themeJSHandler)
	mux.HandleFunc("/api/upload", uploadHandler(lib))
	mux.Handle("/play/", playHandler(dir))
	mux.HandleFunc("/api/games/{name}/session", sessionHandler(dir, store))
	mux.HandleFunc("/api/sessions/{id}/turn", turnHandler(store))
	mux.HandleFunc("/api/sessions/{id}", deleteSessionHandler(store))
	return mux, lib.games
}

// indexHandler renders the library page: a styled table of games.
func indexHandler(lib *library) http.HandlerFunc {
	page := struct {
		Games []web.Game
		Count int
	}{}
	tmpl := web.IndexTemplate()
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		games := lib.list()
		page.Games, page.Count = games, len(games)
		if err := tmpl.Execute(w, page); err != nil {
			logf("index render: %v", err)
		}
	}
}

// gamesJSONHandler serves the library as JSON for client-side sorting/filtering.
func gamesJSONHandler(lib *library) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		setJSON(w, http.StatusOK, lib.list())
	}
}

// uploadHandler accepts a multipart POST carrying a `.grifegm` game (field
// "game"), validates and persists it, and returns the new library entry. Only
// POST is allowed; the request body is capped so a malicious client cannot run
// the server out of memory. The library is refreshed so the new game appears
// immediately.
func uploadHandler(lib *library) http.HandlerFunc {
	const maxUpload = 64 << 20 // 64 MiB
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
		if err := r.ParseMultipartForm(maxUpload); err != nil {
			http.Error(w, "bad upload: "+err.Error(), http.StatusBadRequest)
			return
		}
		file, header, err := r.FormFile("game")
		if err != nil {
			http.Error(w, "no game file: "+err.Error(), http.StatusBadRequest)
			return
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, maxUpload+1))
		if err != nil {
			http.Error(w, "read upload: "+err.Error(), http.StatusBadRequest)
			return
		}
		if int64(len(data)) > maxUpload {
			http.Error(w, "upload too large", http.StatusRequestEntityTooLarge)
			return
		}
		game, err := lib.upload(header.Filename, data)
		if err != nil {
			status := http.StatusBadRequest
			if strings.Contains(err.Error(), "already exists") {
				status = http.StatusConflict
			}
			http.Error(w, err.Error(), status)
			return
		}
		logf("uploaded game %s", game.Name)
		setJSON(w, http.StatusOK, game)
	}
}

// cssHandler serves the embedded stylesheet.
func cssHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Write(web.Asset("assets/style.css"))
}

// playerJSHandler serves the embedded player script.
func playerJSHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Write(web.Asset("assets/player.js"))
}

// i18nJSHandler serves the shared front-end i18n helper.
func i18nJSHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Write(web.Asset("assets/i18n.js"))
}

// themeJSHandler serves the shared front-end theme helper.
func themeJSHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Write(web.Asset("assets/theme.js"))
}

// i18nJSONHandler serves the full translation catalog (all languages) so the
// front-ends can switch language client-side without further round-trips.
func i18nJSONHandler(w http.ResponseWriter, r *http.Request) {
	setJSON(w, http.StatusOK, i18n.All())
}

// playHandler serves the in-browser player page for a game. It only serves the
// HTML shell; the game state lives in a server-side session created by
// POST /api/games/<name>/session (see internal/web).
func playHandler(dir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/play/")
		name = strings.TrimSuffix(name, "/")
		if name == "" || !validName(name) {
			http.NotFound(w, r)
			return
		}
		if _, err := web.LoadGame(filepath.Join(dir, name+".grifegm")); err != nil {
			http.Error(w, "game not loadable: "+err.Error(), http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := web.PlayerTemplate().Execute(w, struct{ Name string }{name}); err != nil {
			logf("player render: %v", err)
		}
	})
}

// sessionHandler creates a playable session: it loads and validates the game,
// registers a fresh session keyed by an opaque id, and returns that id together
// with the game's startup (welcome) bundle from Session.Start.
func sessionHandler(dir string, store *web.SessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := r.PathValue("name")
		if !validName(name) {
			http.NotFound(w, r)
			return
		}
		st, err := web.LoadGame(filepath.Join(dir, name+".grifegm"))
		if err != nil {
			http.Error(w, "game not loadable: "+err.Error(), http.StatusNotFound)
			return
		}
		s := store.Create(name, st)
		setJSON(w, http.StatusOK, map[string]any{
			"session": s.ID(),
			"turn":    s.Start(),
		})
	}
}

// turnHandler runs one command against a session and returns its bundle.
func turnHandler(store *web.SessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		s := store.Get(r.PathValue("id"))
		if s == nil {
			http.Error(w, "unknown session", http.StatusNotFound)
			return
		}
		var req struct {
			Command string `json:"command"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
			return
		}
		setJSON(w, http.StatusOK, s.Turn(req.Command))
	}
}

// deleteSessionHandler removes a session (best-effort cleanup when a player page
// closes).
func deleteSessionHandler(store *web.SessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			w.Header().Set("Allow", http.MethodDelete)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		store.Remove(r.PathValue("id"))
		w.WriteHeader(http.StatusNoContent)
	}
}

// validName guards a route id so it can only address a plain file stem.
func validName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if !(r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r > 127) {
			return false
		}
	}
	return true
}

// setJSON writes v as a JSON response with the given status.
func setJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		logf("json write: %v", err)
	}
}
