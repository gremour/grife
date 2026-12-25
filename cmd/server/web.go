package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strings"
	"time"
)

//go:embed index.tmpl style.css
var assets embed.FS

var indexTmpl = template.Must(template.ParseFS(assets, "index.tmpl"))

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

// newApp loads the library and wires the routes. A missing games folder is
// common on dev machines (the default path won't exist locally), so it is
// logged as a warning and the library served empty rather than refusing to
// start. The returned games slice lets the caller report the library size.
func newApp(dir string) (*http.ServeMux, []Game) {
	games, err := loadLibrary(dir)
	if err != nil {
		logf("warning: games folder: %v (serving an empty library)", err)
		games = nil
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", indexHandler(games))
	mux.HandleFunc("/api/games", gamesJSONHandler(games))
	mux.HandleFunc("/style.css", cssHandler)
	mux.HandleFunc("/play/", playHandler(dir))
	return mux, games
}

// indexHandler renders the library page: a styled table of games.
func indexHandler(games []Game) http.HandlerFunc {
	page := struct {
		Games []Game
		Count int
	}{games, len(games)}
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if err := indexTmpl.Execute(w, page); err != nil {
			logf("index render: %v", err)
		}
	}
}

// gamesJSONHandler serves the library as JSON for client-side sorting/filtering.
func gamesJSONHandler(games []Game) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(games)
	}
}

// cssHandler serves the embedded stylesheet.
func cssHandler(w http.ResponseWriter, r *http.Request) {
	data, _ := assets.ReadFile("style.css")
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Write(data)
}

// playHandler is the stub for the per-game player (a later milestone): it
// confirms the requested game exists in the library. The real in-browser player
// will live here.
func playHandler(dir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/play/")
		name = strings.TrimSuffix(name, "/")
		if name == "" || !validName(name) {
			http.NotFound(w, r)
			return
		}
		path := dir + "/" + name + ".grifegm"
		if _, err := loadOne(path); err != nil {
			http.Error(w, "game not loadable: "+err.Error(), http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, playerStub, name, name)
	}
}

// validName guards the route id so it can only address a plain file stem.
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

const playerStub = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Play %s</title>
<link rel="stylesheet" href="/style.css">
</head>
<body>
<main class="shell">
<h1>%s</h1>
<p class="muted">The in-browser player is not built yet. This route confirms the game
loads from the library.</p>
<p><a class="btn" href="/">Back to library</a></p>
</main>
</body>
</html>`
