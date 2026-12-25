package main

import "unicode/utf8"

// defaultHistoryLimit is how many of the player's most recent commands the
// console player remembers and lets them navigate with the arrow keys.
const defaultHistoryLimit = 100

// history keeps the player's most recent commands, most recent first.
type history struct {
	items []string
	max   int
}

func newHistory(max int) *history {
	return &history{max: max}
}

// add records a new command. Empty lines are ignored, and an immediately
// repeated command is stored only once.
func (h *history) add(cmd string) {
	if cmd == "" {
		return
	}
	if len(h.items) > 0 && h.items[0] == cmd {
		return
	}
	h.items = append([]string{cmd}, h.items...)
	if len(h.items) > h.max {
		h.items = h.items[:h.max]
	}
}

func (h *history) get(i int) string {
	if i < 0 || i >= len(h.items) {
		return ""
	}
	return h.items[i]
}

func (h *history) len() int { return len(h.items) }

// editEventKind identifies one key the line editor understands.
type editEventKind int

const (
	evRune      editEventKind = iota // a printable rune (carried in editEvent.r)
	evBackspace                      // delete one character backwards
	evUp                             // up arrow: older command
	evDown                           // down arrow: newer command / clear the line
	evSubmit                         // enter: submit the line
	evBreak                          // Ctrl-C / Ctrl-D / EOF: abort reading (quit)
	evLeft                           // left arrow: cursor one rune left
	evRight                          // right arrow: cursor one rune right
	evHome                           // Home: cursor to start of line
	evEnd                            // End: cursor to end of line
)

// editEvent is one key press described for the editor.
type editEvent struct {
	kind editEventKind
	r    rune
}

// lineEditor edits a single command line against a shared history. pos is -1
// while the player edits a fresh line, and is the index of the currently shown
// history entry while browsing. draft preserves typed text so that pressing
// down past the newest history entry restores it. cur is the cursor position
// expressed as a rune index into buf (0 = before the first rune), so typed text
// can be corrected anywhere in the line rather than only at its end.
type lineEditor struct {
	hist  *history
	buf   []byte
	pos   int
	draft string
	cur   int
}

func newLineEditor(h *history) *lineEditor {
	return &lineEditor{hist: h, pos: -1}
}

// text returns the current buffer as a string.
func (e *lineEditor) text() string { return string(e.buf) }

// cursorCol returns how many runes sit before the cursor in the current buffer
// (the display column of the cursor relative to just after the prompt).
func (e *lineEditor) cursorCol() int { return e.cur }

// setBuf replaces the buffer from a history entry or draft and parks the cursor
// at the end of the line.
func (e *lineEditor) setBuf(b []byte) {
	e.buf = b
	e.cur = utf8.RuneCount(b)
}

// runes returns the buffer decoded to runes.
func (e *lineEditor) runes() []rune { return []rune(string(e.buf)) }

// storeBuf re-encodes a rune slice back into buf, keeping cur in range.
func (e *lineEditor) storeBuf(rs []rune) {
	e.buf = []byte(string(rs))
	if e.cur > len(rs) {
		e.cur = len(rs)
	}
}

// handle processes one key. It returns submit=true when the line is done and
// should be returned to the caller, and eof=true when reading should abort.
func (e *lineEditor) handle(ev editEvent) (submit, eof bool) {
	switch ev.kind {
	case evSubmit:
		return true, false
	case evBreak:
		return false, true
	case evBackspace:
		if e.cur > 0 {
			rs := e.runes()
			rs = append(rs[:e.cur-1], rs[e.cur:]...)
			e.cur--
			e.storeBuf(rs)
			e.fresh()
		}
		return false, false
	case evUp:
		if e.hist.len() > 0 {
			if e.pos == -1 {
				e.draft = string(e.buf)
				e.setBuf([]byte(e.hist.get(0)))
				e.pos = 0
			} else if e.pos < e.hist.len()-1 {
				e.pos++
				e.setBuf([]byte(e.hist.get(e.pos)))
			}
		}
		return false, false
	case evDown:
		if e.pos != -1 {
			e.pos--
			if e.pos == -1 {
				e.setBuf([]byte(e.draft))
			} else {
				e.setBuf([]byte(e.hist.get(e.pos)))
			}
		}
		return false, false
	case evLeft:
		if e.cur > 0 {
			e.cur--
		}
		return false, false
	case evRight:
		if e.cur < utf8.RuneCount(e.buf) {
			e.cur++
		}
		return false, false
	case evHome:
		e.cur = 0
		return false, false
	case evEnd:
		e.cur = utf8.RuneCount(e.buf)
		return false, false
	case evRune:
		rs := e.runes()
		rs = append(rs, 0)
		copy(rs[e.cur+1:], rs[e.cur:])
		rs[e.cur] = ev.r
		e.cur++
		e.storeBuf(rs)
		e.fresh()
		return false, false
	}
	return false, false
}

// fresh moves the editor back to the fresh draft position after an edit, so the
// current buffer becomes the draft.
func (e *lineEditor) fresh() {
	if e.pos != -1 {
		e.pos = -1
		e.draft = string(e.buf)
	}
}
