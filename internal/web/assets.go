package web

import (
	"embed"
	"html/template"
)

//go:embed assets
var assets embed.FS

// Asset returns the raw bytes of a static asset named by its path within the
// embedded `assets/` tree (e.g. "assets/style.css"), or nil if absent.
func Asset(name string) []byte {
	data, _ := assets.ReadFile(name)
	return data
}

// IndexTemplate is the parsed library table page used by the HTTP index route.
func IndexTemplate() *template.Template {
	return template.Must(template.ParseFS(assets, "assets/index.tmpl"))
}

// PlayerTemplate is the parsed player page shell shared by all transports
// (HTTP `/play/<name>` and the desktop webview). It is rendered with the game
// name and then the front-end script drives the session over the transport.
func PlayerTemplate() *template.Template {
	return template.Must(template.ParseFS(assets, "assets/player.tmpl"))
}
