// Command grifec compiles .grife sources into a release GOB binary.
//
// It reads the given source files through the parser, then runs the executor's
// game validation — the same check the executor performs when a game starts —
// so a game that would break at runtime is rejected at build time. On success it
// writes the serialized State to the -o file. grifec is the gate between the
// author's sources and a released, playable game.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gremour/grife/executor"
	"github.com/gremour/grife/parser"
	"github.com/gremour/grife/serializer"
)

func main() {
	out := flag.String("o", "", "path of the .grifegm file to write")
	flag.Usage = usage
	flag.Parse()

	if *out == "" || flag.NArg() == 0 {
		usage()
		os.Exit(2)
	}

	p := parser.New()
	for _, path := range flag.Args() {
		data, err := os.ReadFile(path)
		if err != nil {
			fail("%v", err)
		}
		if err := p.AddFile(filepath.Base(path), data); err != nil {
			fail("%v", err)
		}
	}
	st, err := p.Finalize()
	if err != nil {
		fail("%v", err)
	}

	// Release-time validation: reject anything that would break the executor at
	// runtime. This is intentionally not a parser concern (the parser stays
	// game-agnostic), so grifec reuses the executor's own contract check.
	if err := executor.Validate(st); err != nil {
		fail("invalid game: %v", err)
	}

	data, err := serializer.Marshal(st)
	if err != nil {
		fail("serialize: %v", err)
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		fail("%v", err)
	}
	fmt.Printf("grifec: validated %d source file(s) and wrote %s\n", flag.NArg(), *out)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "grifec: "+format+"\n", args...)
	os.Exit(1)
}

func usage() {
	fmt.Fprint(os.Stderr, `usage: grifec -o <output.grifegm> <file.grife> [<file2.grife> ...]

Compiles .grife sources into a release grife game (a .grifegm file holding a
GOB-serialized state). It parses the sources, runs
the executor's game validation (the player contract, etc.), and writes the
.grifegm to -o. It exits with a non-zero status on any parse, validation or
serialization error.
`)
}
