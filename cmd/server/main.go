// Command server is the grife web player host: it serves a library of released
// `.grifegm` games over HTTP. The index page shows the library as a styled HTML
// table (title, author, tags, file size) with a Play button, and an `/api/games`
// JSON endpoint feeds the list to a script for client-side sorting/filtering.
// A per-game session (the actual in-browser player) is a later milestone; for
// now `/play/<name>` is a stub confirming the game is loadable.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
)

func main() {
	addr := flag.String("addr", "0.0.0.0", "address/interface to listen on")
	port := flag.Int("port", 8080, "TCP port to listen on")
	dir := flag.String("games", "/var/lib/grife/games", "folder containing the .grifegm games")
	flag.Usage = usage
	flag.Parse()

	mux, games := newApp(*dir)
	log.Printf("library: %d game(s)", len(games))

	host := net.JoinHostPort(*addr, fmt.Sprintf("%d", *port))
	log.Printf("listening on http://%s", host)
	if err := http.ListenAndServe(host, logRequests(mux)); err != nil {
		log.Fatalf("server: %v", err)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, "grife web player server. Version %s\n", version)
	fmt.Fprintf(os.Stderr, "Usage:\n%s [flags]\n", os.Args[0])
	fmt.Fprintln(os.Stderr, "Flags:")
	flag.PrintDefaults()
}

var version = "dev"
