//go:build !windows

package main

import (
	"os"
	"testing"
)

// TestReadArrow verifies that the escape sequences following ESC are decoded to
// the expected navigation command. The bytes written to the pipe are exactly
// what the caller would feed readArrow after already consuming the leading ESC.
func TestReadArrow(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"[A", "up"},
		{"[B", "down"},
		{"[C", "right"},
		{"[D", "left"},
		{"[H", "home"},
		{"[F", "end"},
		{"[1~", "home"}, // rxvt-style Home
		{"[4~", "end"},  // rxvt-style End
		{"[Z", ""},      // unrecognised
		{"O", ""},       // not CSI
		{"", ""},        // incomplete
	}
	for _, c := range cases {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatalf("pipe: %v", err)
		}
		if _, err := w.WriteString(c.in); err != nil {
			t.Fatalf("write %q: %v", c.in, err)
		}
		w.Close()
		got := readArrow(r)
		r.Close()
		if got != c.want {
			t.Errorf("readArrow(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
