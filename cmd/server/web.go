package main

import (
	"encoding/json"
	"log"
	"net/http"
	"path/filepath"
	"strings"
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

// newApp loads the library, wires the routes and returns the mux plus the
// library index. A missing games folder is common on dev machines (the default
// path won't exist locally), so it is logged as a warning and the library
// served empty rather than refusing to start.
func newApp(dir string) (*http.ServeMux, []web.Game) {
	games, err := web.LoadLibrary(dir)
	if err != nil {
		logf("warning: games folder: %v (serving an empty library)", err)
		games = nil
	}
	store := web.NewSessionStore()
	mux := http.NewServeMux()
	mux.HandleFunc("/", indexHandler(games))
	mux.HandleFunc("/api/games", gamesJSONHandler(games))
	mux.HandleFunc("/api/i18n.json", i18nJSONHandler)
	mux.HandleFunc("/style.css", cssHandler)
	mux.HandleFunc("/player.js", playerJSHandler)
	mux.HandleFunc("/i18n.js", i18nJSHandler)
	mux.HandleFunc("/theme.js", themeJSHandler)
	mux.Handle("/play/", playHandler(dir))
	mux.HandleFunc("/api/games/{name}/session", sessionHandler(dir, store))
	mux.HandleFunc("/api/sessions/{id}/turn", turnHandler(store))
	mux.HandleFunc("/api/sessions/{id}", deleteSessionHandler(store))
	return mux, games
}

// indexHandler renders the library page: a styled table of games.
func indexHandler(games []web.Game) http.HandlerFunc {
	page := struct {
		Games []web.Game
		Count int
	}{games, len(games)}
	tmpl := web.IndexTemplate()
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if err := tmpl.Execute(w, page); err != nil {
			logf("index render: %v", err)
		}
	}
}

// gamesJSONHandler serves the library as JSON for client-side sorting/filtering.
func gamesJSONHandler(games []web.Game) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		setJSON(w, http.StatusOK, games)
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
