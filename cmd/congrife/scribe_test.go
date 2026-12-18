package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gremour/grife/serializer"
)

func TestScribeRecordsSessionPlain(t *testing.T) {
	st, err := serializer.Unmarshal(loadGameState(t))
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	path := filepath.Join(t.TempDir(), "session.log")
	scr, err := openScribe(path)
	if err != nil {
		t.Fatalf("openScribe: %v", err)
	}

	var in bytes.Buffer
	in.WriteString("идти восток\n") // valid move
	in.WriteString("прыгать\n")     // unknown verb -> unknown_verb hook
	in.WriteString("выход\n")

	var out bytes.Buffer
	if err := play(st, &in, &out, scr, false, false); err != nil {
		t.Fatalf("play: %v", err)
	}
	if err := scr.close(); err != nil {
		t.Fatalf("close scribe: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read script: %v", err)
	}
	got := string(data)

	for _, want := range []string{
		"> идти восток\n", // the command echoed
		"Погреб кухни",    // the move's result
		"<b>",             // markup is kept in the transcript
		"<i>",
		"Не понимаю глагол 'прыгать'", // the unknown_verb hook's reply row
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("transcript missing %q:\n%s", want, got)
		}
	}
	// No terminal coloring may leak into the file.
	if strings.Contains(got, "\x1b") {
		t.Fatalf("transcript must have no ANSI escape codes:\n%q", got)
	}
}

func TestScribeCommentRecordedNotExecuted(t *testing.T) {
	st, err := serializer.Unmarshal(loadGameState(t))
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	path := filepath.Join(t.TempDir(), "session.log")
	scr, err := openScribe(path)
	if err != nil {
		t.Fatalf("openScribe: %v", err)
	}

	var in bytes.Buffer
	in.WriteString("невалидная команда\n") // would error if executed (stays a mystery)
	in.WriteString("> замечание ревьювера\n")
	in.WriteString("выход\n")

	var out bytes.Buffer
	if err := play(st, &in, &out, scr, false, false); err != nil {
		t.Fatalf("play: %v", err)
	}
	if err := scr.close(); err != nil {
		t.Fatalf("close scribe: %v", err)
	}

	data, _ := os.ReadFile(path)
	got := string(data)

	// The comment goes to the transcript verbatim.
	if !strings.Contains(got, "> замечание ревьювера\n") {
		t.Fatalf("transcript missing the comment:\n%s", got)
	}
	// It must NOT be echoed behind a prompt or treated as a command.
	if strings.Contains(got, "\n> > замечание") {
		t.Fatalf("comment was echoed as a command in the transcript:\n%s", got)
	}
	// And it must never reach the executor: an unknown verb would be answered
	// (or error), not treated as a comment.
	if strings.Contains(out.String(), "замечание") {
		t.Fatalf("comment leaked into the executor output: %q", out.String())
	}
}

func TestIsComment(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"> заметка", true},
		{"  > заметка", true},
		{"\t> заметка", true},
		{">заметка без пробела", true},
		{"идти восток", false},
		{"", false},
		{"  ", false},
		{"", false},
	} {
		if got := isComment(tc.in); got != tc.want {
			t.Errorf("isComment(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestScribeNoPathReturnsNil(t *testing.T) {
	scr, err := openScribe("")
	if err != nil {
		t.Fatalf("openScribe(\"\"): %v", err)
	}
	if scr != nil {
		t.Fatalf("openScribe(\"\") = %#v, want nil", scr)
	}
}

func TestScribeMethodsOnNil(t *testing.T) {
	var scr *scribe
	scr.line("x")    // must not panic
	scr.command("x") // must not panic
	scr.close()      // must not panic
}
