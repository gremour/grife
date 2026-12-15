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
// normal output and errors (prefixed [ERROR]) go to stdout, and that the exit
// verb stops the loop.
func TestPlay(t *testing.T) {
	st, err := serializer.Unmarshal(loadGameState(t))
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	var in bytes.Buffer
	in.WriteString("идти восток\n")
	in.WriteString("прыгать\n") // unknown verb -> answered by the unknown_verb hook
	in.WriteString("выход\n")   // the exit verb stops the loop
	in.WriteString("летать\n")  // must not run (after exit)

	var out bytes.Buffer
	if err := play(st, &in, &out, nil, false, false); err != nil {
		t.Fatalf("play: %v", err)
	}
	got := out.String()

	// The command after "выход" must not run: "летать" is an unknown verb, so
	// if it had been executed it would appear on stdout. It must not.
	if strings.Contains(got, "летать") {
		t.Fatalf("a command after exit must not run, got it on stdout:\n%s", got)
	}
	// A valid move's description goes to stdout.
	if !strings.Contains(got, "Погреб кухни") {
		t.Fatalf("stdout missing the cellar description:\n%s", got)
	}
	// Startup text appears on stdout before the loop.
	if !strings.Contains(got, "нужна помощь") {
		t.Fatalf("stdout missing the startup intro text:\n%s", got)
	}
	// The prompt is shown before each command.
	if !strings.Contains(got, "> ") {
		t.Fatalf("stdout missing the '> ' prompt:\n%s", got)
	}
	// The unknown verb is answered by the game's unknown_verb hook (not an error).
	if !strings.Contains(got, "Не понимаю глагол прыгать") {
		t.Fatalf("stdout missing the unknown_verb hook's reply:\n%s", got)
	}
}

// TestPlayVerbose checks that with verbose=true the debug() lines are written to
// stdout (and not otherwise), while the verb's normal result goes to stdout in
// both modes. Uses an inline game whose `foo` verb emits a debug line.
func TestPlayVerbose(t *testing.T) {
	const src = `verb:
.do: cmd => "unimplemented"

room0:

*player:
player: *player
.location: @room0

foo: verb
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

	feed := func(verbose, color bool) string {
		var in bytes.Buffer
		in.WriteString("тест\n")
		var out bytes.Buffer
		if err := play(st, &in, &out, nil, verbose, color); err != nil {
			t.Fatalf("play(verbose=%v): %v", verbose, err)
		}
		return out.String()
	}

	outOff := feed(false, false)
	if !strings.Contains(outOff, "Done.") {
		t.Fatalf("normal result must be on stdout in non-verbose mode:\n%s", outOff)
	}
	if strings.Contains(outOff, "hooked") {
		t.Fatalf("debug line leaked to stdout without -v:\n%s", outOff)
	}
	if strings.Contains(outOff, "[ERROR]") {
		t.Fatalf("no command errors expected, got %q", outOff)
	}

	outOn := feed(true, false)
	if !strings.Contains(outOn, "[DEBUG] hooked") {
		t.Fatalf("debug line missing its [DEBUG] prefix on stdout with -v:\n%s", outOn)
	}
	if !strings.Contains(outOn, "Done.") {
		t.Fatalf("normal result missing with -v:\n%s", outOn)
	}

	// With color enabled the debug line is wrapped in ANSI brown/escape codes,
	// and the verb's plain result is left uncolored.
	outCol := feed(true, true)
	if !strings.Contains(outCol, ansiBrown+"[DEBUG] hooked"+ansiReset) {
		t.Fatalf("debug line not colored when color is on:\n%s", outCol)
	}
	if strings.Contains(outCol, "[DEBUG] Done.") {
		t.Fatalf("the verb's normal result must not be debug-colored:\n%s", outCol)
	}
}

// TestPlayErrorColoring checks that command errors go to stdout with an
// "[ERROR] " prefix, and that with color enabled they are wrapped in the dark
// red ANSI sequence. A genuine error is used (a verb whose `.do` is not a
// function or string); unknown-verb/subject replies now come from the game's
// hooks, not from the executor.
func TestPlayErrorColoring(t *testing.T) {
	const src = `verb:
.do: cmd => "unimplemented"
room0:

*player:
player: *player
.location: @room0

boom: verb
.name: бум
.do: 123
`
	p := parser.New()
	if err := p.AddFile("t.grife", []byte(src)); err != nil {
		t.Fatalf("parse: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("finalize: %v", err)
	}

	feed := func(color bool) string {
		var in bytes.Buffer
		in.WriteString("бум\n")
		var out bytes.Buffer
		if err := play(st, &in, &out, nil, false, color); err != nil {
			t.Fatalf("play(color=%v): %v", color, err)
		}
		return out.String()
	}

	const wantErr = "[ERROR] verb 'do' must be a function or a string: бум"
	plain := feed(false)
	if !strings.Contains(plain, wantErr) {
		t.Fatalf("error missing its [ERROR] prefix on stdout:\n%s", plain)
	}
	if strings.Contains(plain, "\x1b") {
		t.Fatalf("no ANSI codes expected without color:\n%q", plain)
	}

	col := feed(true)
	if !strings.Contains(col, ansiRed+wantErr+ansiReset) {
		t.Fatalf("error not colored dark red when color is on:\n%s", col)
	}
}
