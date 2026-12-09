package main

import (
	"fmt"
	"io"
	"os"
)

// scribe writes a plain-text transcript of a congrife session: the player's
// commands and the game's stdout/stderr output, with terminal coloring stripped.
// The game's own markup (<b>, <i>) is kept as-is — a transcript is meant to hold
// the executor's result, not console rendering artifacts.
type scribe struct {
	w io.Writer
}

// openScribe opens a log file for the session. It returns a nil *scribe when
// path is empty (no --scribe given).
func openScribe(path string) (*scribe, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	return &scribe{w: f}, nil
}

// line writes one output line (plain, never colored).
func (s *scribe) line(text string) {
	if s == nil || s.w == nil {
		return
	}
	fmt.Fprintln(s.w, text)
}

// command records a command the player submitted, echoing it behind the "> "
// prompt (the real prompting is terminal-only).
func (s *scribe) command(text string) {
	if s == nil || text == "" {
		return
	}
	s.line("> " + text)
}

func (s *scribe) close() error {
	if s == nil {
		return nil
	}
	if c, ok := s.w.(io.Closer); ok {
		return c.Close()
	}
	return nil
}
