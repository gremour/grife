//go:build wails

package main

import (
	"flag"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
)

// version is the release version, stamped at build time by the GUI build scripts
// (build_gui_linux.sh / build_gui_windows.sh, and build_linux.sh / build_windows.sh
// for the CLI tools), so the running window can show which build it is:
//
//	go build -tags "wails production" -ldflags "-X main.version=<ver>" ./cmd/grife
//
// It builds to "dev" when no stamp is supplied. See cmd/congrife and cmd/grifec
// for the same convention.
var version = "dev"

// main is the desktop (Wails) entry point. It builds the binding root (App),
// serves the embedded front-end plus the shared internal/web stylesheet, and
// runs the window. All game/session logic is in internal/web; this file only
// wires it to the native window (architecture-web.md §6).
//
// It is compiled only under the `wails` build tag; see main.go.
func main() {
	dir := flag.String("games", "/var/lib/grife/games", "folder containing the .grifegm games")
	flag.Parse()

	app := NewApp(*dir)

	err := wails.Run(&options.App{
		Title:     "Grife " + version,
		Width:     1040,
		Height:    720,
		MinWidth:  760,
		MinHeight: 520,
		AssetServer: &assetserver.Options{
			Assets:  frontendSub(),
			Handler: assetHandler(),
		},
		Bind: []interface{}{app},
		Linux: &linux.Options{
			// On-demand rather than never: the default (Linux==nil) disables
			// hardware acceleration, which would make the game output jumpy.
			WebviewGpuPolicy: linux.WebviewGpuPolicyOnDemand,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
