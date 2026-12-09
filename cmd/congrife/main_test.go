package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/gremour/grife/parser"
	"github.com/gremour/grife/serializer"
)

// loadGameState parses the sample game (stdlib + testgame) and returns its GOB
// bytes, mirroring what `grifec` produces for a released game.
func loadGameState(t *testing.T) []byte {
	t.Helper()
	p := parser.New()
	for _, f := range []struct{ name, path string }{
		{"stdlib", "../../stdlib/stdru.grife"},
		{"game", "../../examples/testgame.grife"},
	} {
		data, err := os.ReadFile(f.path)
		if err != nil {
			t.Fatalf("read %s: %v", f.path, err)
		}
		if err := p.AddFile(f.name, data); err != nil {
			t.Fatalf("parse %s: %v", f.path, err)
		}
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("finalize: %v", err)
	}
	data, err := serializer.Marshal(st)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return data
}

// TestPlay drives the game loop end to end over a decoded GOB, checking that
// normal output and debug go to stdout, errors to stderr, and that "exit" stops
// the loop.
func TestPlay(t *testing.T) {
	st, err := serializer.Unmarshal(loadGameState(t))
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	var in bytes.Buffer
	in.WriteString("идти восток\n")
	in.WriteString("прыгать\n") // unknown verb -> stderr
	in.WriteString("exit\n")    // stop the loop
	in.WriteString("летать\n")  // must not run (after exit)

	var out, errOut bytes.Buffer
	if err := play(st, &in, &out, &errOut, nil, false, false); err != nil {
		t.Fatalf("play: %v", err)
	}

	// The command after "exit" must not run: "летать" is an unknown verb, so if
	// it had been executed it would show up on stderr. It must not.
	if strings.Contains(errOut.String(), "летать") {
		t.Fatalf("a command after exit must not run, got it on stderr:\n%s", errOut.String())
	}
	// A valid move's description goes to stdout.
	if !strings.Contains(out.String(), "Погреб кухни") {
		t.Fatalf("stdout missing the cellar description:\n%s", out.String())
	}
	// Startup text appears on stdout before the loop.
	if !strings.Contains(out.String(), "нужна помощь") {
		t.Fatalf("stdout missing the __intro startup text:\n%s", out.String())
	}
	// The prompt is shown before each command.
	if !strings.Contains(out.String(), "> ") {
		t.Fatalf("stdout missing the '> ' prompt:\n%s", out.String())
	}
	// The unknown verb is an error on stderr.
	if !strings.Contains(errOut.String(), "unknown verb: прыгать") {
		t.Fatalf("stderr missing the unknown-verb error:\n%s", errOut.String())
	}
}

// TestPlayVerbose checks that with verbose=true the debug() lines are written to
// stdout (and not otherwise), while the verb's normal result goes to stdout in
// both modes. Uses an inline game whose `foo` verb emits a debug line.
func TestPlayVerbose(t *testing.T) {
	const src = `__verb:
.do: cmd => "unimplemented"

room0:

__player:
.location: @room0

foo: __verb
.name: "тест"
.do: () => {
    debug("hooked")
    "done"
}
`
	p := parser.New()
	if err := p.AddFile("t.grife", []byte(src)); err != nil {
		t.Fatalf("parse: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("finalize: %v", err)
	}

	feed := func(verbose, color bool) (string, string) {
		var in bytes.Buffer
		in.WriteString("тест\n")
		var out, errOut bytes.Buffer
		if err := play(st, &in, &out, &errOut, nil, verbose, color); err != nil {
			t.Fatalf("play(verbose=%v): %v", verbose, err)
		}
		return out.String(), errOut.String()
	}

	outOff, errOff := feed(false, false)
	if !strings.Contains(outOff, "done") {
		t.Fatalf("normal result must be on stdout in non-verbose mode:\n%s", outOff)
	}
	if strings.Contains(outOff, "hooked") {
		t.Fatalf("debug line leaked to stdout without -v:\n%s", outOff)
	}
	if errOff != "" {
		t.Fatalf("no command errors expected, got %q", errOff)
	}

	outOn, _ := feed(true, false)
	if !strings.Contains(outOn, "[DEBUG] hooked") {
		t.Fatalf("debug line missing its [DEBUG] prefix on stdout with -v:\n%s", outOn)
	}
	if !strings.Contains(outOn, "done") {
		t.Fatalf("normal result missing with -v:\n%s", outOn)
	}

	// With color enabled the debug line is wrapped in ANSI brown/escape codes,
	// and the verb's plain result is left uncolored.
	outCol, _ := feed(true, true)
	if !strings.Contains(outCol, ansiBrown+"[DEBUG] hooked"+ansiReset) {
		t.Fatalf("debug line not colored when color is on:\n%s", outCol)
	}
	if strings.Contains(outCol, "[DEBUG] done") {
		t.Fatalf("the verb's normal result must not be debug-colored:\n%s", outCol)
	}
}
