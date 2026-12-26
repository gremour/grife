//go:build !wails

// Command grife is the native desktop player for grife games. It is a Wails
// build of the web player: it reuses the shared game-session core in
// internal/web and drives it over Wails bindings instead of HTTP (cmd/server is
// the HTTP transport of the same core — see architecture-web.md §6).
//
// Because it is a GUI built on Wails (cgo + a system webview), the real binary
// is compiled with the `wails` and `production` build tags on a machine that has
// Wails' native dependencies installed (libgtk-3-dev + libwebkit2gtk-4.0-dev on
// Linux). `production` is Wails' own tag that compiles the real window — without
// it Wails installs a stub that errors at runtime; `wails build` adds it
// automatically, so prefer the GUI build scripts (build_gui_linux.sh /
// build_gui_windows.sh):
//
//	./build_gui_linux.sh
//	# or:  go build -tags "wails production" ./cmd/grife
//
// A plain `go build ./...` (no tag) compiles this fallback main instead, so the
// rest of the repository builds and tests without the native toolchain. The
// actual desktop entry point (bindings, asset server, wails.Run) lives in
// main_wails.go / app.go / assets.go, all guarded by the `wails` build tag.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "grife: the desktop player is a Wails build and needs the native toolchain.")
	fmt.Fprintln(os.Stderr, "Build it with the GUI build scripts (they set the required build tags):")
	fmt.Fprintln(os.Stderr, "    ./build_gui_linux.sh   # or: go build -tags \"wails production\" ./cmd/grife")
	os.Exit(1)
}
