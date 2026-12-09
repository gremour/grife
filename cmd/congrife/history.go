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
	evCancel                         // Ctrl-C: cancel the current line
	evBreak                          // Ctrl-D / EOF: abort reading
)

// editEvent is one key press described for the editor.
type editEvent struct {
	kind editEventKind
	r    rune
}

// lineEditor edits a single command line against a shared history. pos is -1
// while the player edits a fresh line, and is the index of the currently shown
// history entry while browsing. draft preserves typed text so that pressing
// down past the newest history entry restores it.
type lineEditor struct {
	hist  *history
	buf   []byte
	pos   int
	draft string
}

func newLineEditor(h *history) *lineEditor {
	return &lineEditor{hist: h, pos: -1}
}

// text returns the current buffer as a string.
func (e *lineEditor) text() string { return string(e.buf) }

// handle processes one key. It returns submit=true when the line is done and
// should be returned to the caller, and eof=true when reading should abort.
func (e *lineEditor) handle(ev editEvent) (submit, eof bool) {
	switch ev.kind {
	case evSubmit:
		return true, false
	case evBreak:
		return false, true
	case evCancel:
		e.buf = e.buf[:0]
		e.pos = -1
		e.draft = ""
		return false, false
	case evBackspace:
		if len(e.buf) > 0 {
			_, size := utf8.DecodeLastRune(e.buf)
			e.buf = e.buf[:len(e.buf)-size]
			e.fresh()
		}
		return false, false
	case evUp:
		if e.hist.len() > 0 {
			if e.pos == -1 {
				e.draft = string(e.buf)
				e.buf = []byte(e.hist.get(0))
				e.pos = 0
			} else if e.pos < e.hist.len()-1 {
				e.pos++
				e.buf = []byte(e.hist.get(e.pos))
			}
		}
		return false, false
	case evDown:
		if e.pos != -1 {
			e.pos--
			if e.pos == -1 {
				e.buf = []byte(e.draft)
			} else {
				e.buf = []byte(e.hist.get(e.pos))
			}
		}
		return false, false
	case evRune:
		e.buf = utf8.AppendRune(e.buf, ev.r)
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
