//go:build wails

package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"
	"path"
	"strings"

	"github.com/gremour/grife/internal/web"
)

//go:embed frontend
var frontendFS embed.FS

// frontendSub presents the Wails front-end (index.html, player.js) at the asset
// server root: "/" maps to frontend/index.html. index.html pulls the shared
// stylesheet from internal/web via assetHandler below.
func frontendSub() fs.FS {
	sub, err := fs.Sub(frontendFS, "frontend")
	if err != nil {
		log.Fatalf("grife: frontend embed: %v", err)
	}
	return sub
}

// assetHandler serves the shared web assets (first the stylesheet) from
// internal/web for the desktop front-end, so it reuses the exact same look as
// the web player instead of carrying a private copy. The Wails asset server
// tries the embedded frontend FS first and falls back to this handler for
// paths it does not hold (e.g. /assets/style.css).
func assetHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := path.Clean(strings.TrimPrefix(r.URL.Path, "/"))
		data := web.Asset(name)
		if data == nil {
			http.NotFound(w, r)
			return
		}
		switch path.Ext(name) {
		case ".css":
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		case ".js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		}
		w.Write(data)
	})
}
