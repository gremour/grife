package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestHistoryAddAndOrder(t *testing.T) {
	h := newHistory(100)
	h.add("foo")
	h.add("bar")
	h.add("baz")
	if h.len() != 3 {
		t.Fatalf("len = %d, want 3", h.len())
	}
	want := []string{"baz", "bar", "foo"}
	if !equalStrings(h.items, want) {
		t.Fatalf("items = %q, want %q", h.items, want)
	}
}

func TestHistoryIgnoresEmptyAndRepeat(t *testing.T) {
	h := newHistory(100)
	h.add("")
	h.add("foo")
	h.add("foo") // consecutive repeat dropped
	if h.len() != 1 {
		t.Fatalf("len = %d, want 1", h.len())
	}
	if h.items[0] != "foo" {
		t.Fatalf("items[0] = %q, want foo", h.items[0])
	}
}

func TestHistoryCap(t *testing.T) {
	h := newHistory(3)
	for _, c := range []string{"a", "b", "c", "d", "e"} {
		h.add(c)
	}
	if h.len() != 3 {
		t.Fatalf("len = %d, want 3", h.len())
	}
	// Oldest dropped: e, d, c remain.
	want := []string{"e", "d", "c"}
	if !equalStrings(h.items, want) {
		t.Fatalf("items = %q, want %q", h.items, want)
	}
}

func TestEditorFreshUpDown(t *testing.T) {
	h := newHistory(100)
	h.add("first")
	h.add("second")
	ed := newLineEditor(h)

	// Fresh prompt: first up shows the previous (most recent) command.
	if _, eof := ed.handle(editEvent{kind: evUp}); eof {
		t.Fatalf("unexpected eof")
	}
	if got := ed.text(); got != "second" {
		t.Fatalf("after first up = %q, want second", got)
	}

	// Up again: older command.
	ed.handle(editEvent{kind: evUp})
	if got := ed.text(); got != "first" {
		t.Fatalf("after second up = %q, want first", got)
	}

	// Down: back to the newer command.
	ed.handle(editEvent{kind: evDown})
	if got := ed.text(); got != "second" {
		t.Fatalf("after down = %q, want second", got)
	}

	// Down at the newest command clears the prompt back to the (empty) draft.
	ed.handle(editEvent{kind: evDown})
	if got := ed.text(); got != "" {
		t.Fatalf("after down past newest = %q, want cleared", got)
	}
}

func TestEditorUpOnEmptyHistory(t *testing.T) {
	ed := newLineEditor(newHistory(100))
	ed.handle(editEvent{kind: evUp})
	if got := ed.text(); got != "" {
		t.Fatalf("up on empty history must be a no-op, got %q", got)
	}
}

func TestEditorDraftPreserved(t *testing.T) {
	h := newHistory(100)
	h.add("go")
	ed := newLineEditor(h)

	// Type a draft.
	for _, r := range "привет" {
		ed.handle(editEvent{kind: evRune, r: r})
	}
	if got := ed.text(); got != "привет" {
		t.Fatalf("typed draft = %q, want привет", got)
	}

	// Up grabs the command, then down restores the draft.
	ed.handle(editEvent{kind: evUp})
	ed.handle(editEvent{kind: evDown})
	if got := ed.text(); got != "привет" {
		t.Fatalf("down after up must restore the draft, got %q", got)
	}
}

func TestEditorBackspaceRune(t *testing.T) {
	ed := newLineEditor(newHistory(100))
	for _, r := range "привет" {
		ed.handle(editEvent{kind: evRune, r: r})
	}
	ed.handle(editEvent{kind: evBackspace})
	if got := ed.text(); got != "приве" {
		t.Fatalf("after backspace = %q, want приве", got)
	}
}

func TestEditorCursorMovement(t *testing.T) {
	ed := newLineEditor(newHistory(100))
	for _, r := range "тест" {
		ed.handle(editEvent{kind: evRune, r: r})
	}
	if got := ed.cursorCol(); got != 4 {
		t.Fatalf("cursor = %d, want 4", got)
	}

	// Left twice, type, end up with the rune inserted in the middle.
	ed.handle(editEvent{kind: evLeft})
	ed.handle(editEvent{kind: evLeft})
	ed.handle(editEvent{kind: evRune, r: rune('ь')})
	if got := ed.text(); got != "теьст" {
		t.Fatalf("middle insert = %q, want теьст", got)
	}

	// Home puts the cursor at the start; typing there prepends.
	ed.handle(editEvent{kind: evHome})
	ed.handle(editEvent{kind: evRune, r: rune('а')})
	if got := ed.text(); got != "атеьст" {
		t.Fatalf("prepend = %q, want атеьст", got)
	}

	// End moves to the end; backspace deletes the last rune.
	ed.handle(editEvent{kind: evEnd})
	ed.handle(editEvent{kind: evBackspace})
	if got := ed.text(); got != "атеьс" {
		t.Fatalf("backspace at end = %q, want атеьс", got)
	}
}

func TestEditorBackspaceInMiddle(t *testing.T) {
	ed := newLineEditor(newHistory(100))
	for _, r := range "абвг" {
		ed.handle(editEvent{kind: evRune, r: r})
	}
	// Cursor is at the end (after 'г'). Move one rune left so the cursor sits
	// before 'г', then delete: the rune before the cursor ('в') goes.
	ed.handle(editEvent{kind: evLeft})
	if got := ed.cursorCol(); got != 3 {
		t.Fatalf("cursor = %d, want 3", got)
	}
	ed.handle(editEvent{kind: evBackspace})
	if got := ed.text(); got != "абг" {
		t.Fatalf("delete middle rune = %q, want абг", got)
	}

	// Now the cursor is before 'г' in "абг"; backspace removes the rune before
	// it, leaving "аг".
	ed.handle(editEvent{kind: evBackspace})
	if got := ed.text(); got != "аг" {
		t.Fatalf("delete second = %q, want аг", got)
	}
}

func TestEditorSubmit(t *testing.T) {
	ed := newLineEditor(newHistory(100))
	for _, r := range "идти восток" {
		ed.handle(editEvent{kind: evRune, r: r})
	}
	submit, eof := ed.handle(editEvent{kind: evSubmit})
	if !submit || eof {
		t.Fatalf("submit = %v eof = %v, want true/false", submit, eof)
	}
	if got := ed.text(); got != "идти восток" {
		t.Fatalf("submitted = %q, want идти восток", got)
	}
}

func TestEditorBreak(t *testing.T) {
	ed := newLineEditor(newHistory(100))
	_, eof := ed.handle(editEvent{kind: evBreak})
	if !eof {
		t.Fatalf("break must set eof")
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func Example_lineEditorBrowsing() {
	h := newHistory(100)
	h.add("первая")
	h.add("вторая")
	h.add("третья")
	ed := newLineEditor(h)
	var out []string
	for _, ev := range []editEvent{
		{kind: evUp}, {kind: evUp}, {kind: evUp}, {kind: evDown}, {kind: evDown},
	} {
		ed.handle(ev)
		out = append(out, ed.text())
	}
	fmt.Println(strings.Join(out, "\n"))
	// Output:
	// третья
	// вторая
	// первая
	// вторая
	// третья
}
