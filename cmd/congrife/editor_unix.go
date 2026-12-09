//go:build !windows

package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

const esc = '\x1b'

// readLineTerm reads one command line from an interactive terminal f, printing
// a prompt and supporting command-history navigation with the up/down arrow
// keys. cursorLeft and cursorRight are accepted and ignored (only the end of
// the line is editable for now). The returned line contains no trailing
// newline. io.EOF is returned when reading is aborted (Ctrl-D on an empty
// line, or input exhaustion).
func readLineTerm(f *os.File, out io.Writer, hist *history, prompt string) (string, error) {
	restore, err := makeRaw(f)
	if err != nil {
		return readLineFallback(f, out, prompt)
	}
	defer restore()

	ed := newLineEditor(hist)
	render := func() {
		fmt.Fprintf(out, "\r\x1b[K%s%s", prompt, ed.text())
	}
	render()

	var one [1]byte
	for {
		n, rerr := f.Read(one[:])
		if n == 0 || rerr != nil {
			fmt.Fprintln(out)
			return "", io.EOF
		}
		b := one[0]

		var ev editEvent
		var handled bool
		switch {
		case b == '\r' || b == '\n':
			ev = editEvent{kind: evSubmit}
			handled = true
		case b == esc:
			switch readArrow(f) {
			case "up":
				ev = editEvent{kind: evUp}
				handled = true
			case "down":
				ev = editEvent{kind: evDown}
				handled = true
			default:
				// Left/right and other escapes: not handled yet.
			}
		case b == 0x03: // Ctrl-C
			ev = editEvent{kind: evCancel}
			handled = true
		case b == 0x04: // Ctrl-D
			ev = editEvent{kind: evBreak}
			handled = true
		case b == 0x7f || b == 0x08: // Backspace / DEL
			ev = editEvent{kind: evBackspace}
			handled = true
		case b >= 0x20 && b < 0x7f:
			ev = editEvent{kind: evRune, r: rune(b)}
			handled = true
		case b >= 0x80:
			// Leading byte of a multi-byte UTF-8 sequence.
			size := runeLen(b)
			seq := make([]byte, size)
			seq[0] = b
			if _, rerr := io.ReadFull(f, seq[1:]); rerr != nil {
				fmt.Fprintln(out)
				return "", io.EOF
			}
			r, _ := utf8.DecodeRune(seq)
			if r != utf8.RuneError {
				ev = editEvent{kind: evRune, r: r}
				handled = true
			}
		}

		if !handled {
			continue
		}
		submit, eof := ed.handle(ev)
		if eof {
			fmt.Fprintln(out)
			return "", io.EOF
		}
		if submit {
			fmt.Fprintln(out)
			return ed.text(), nil
		}
		render()
	}
}

// readArrow consumes the bytes following an ESC and returns "up"/"down" for the
// corresponding arrow key, or "" for anything else (left/right, or a stub).
func readArrow(f *os.File) string {
	var rest [2]byte
	if _, err := io.ReadFull(f, rest[:]); err != nil {
		return ""
	}
	if rest[0] != '[' {
		return ""
	}
	switch rest[1] {
	case 'A':
		return "up"
	case 'B':
		return "down"
	}
	return ""
}

// runeLen returns the encoded length of the UTF-8 sequence a leading byte b
// starts (1 for ASCII or an invalid continuation byte).
func runeLen(b byte) int {
	switch {
	case b&0x80 == 0:
		return 1
	case b&0xE0 == 0xC0:
		return 2
	case b&0xF0 == 0xE0:
		return 3
	case b&0xF8 == 0xF0:
		return 4
	}
	return 1
}

// makeRaw switches a terminal file descriptor into raw mode (no echo, no line
// buffering, no signal processing) so single keystrokes can be read. It returns
// a function that restores the previous settings.
func makeRaw(f *os.File) (func(), error) {
	var t syscall.Termios
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TCGETS, uintptr(unsafe.Pointer(&t))); errno != 0 {
		return nil, errno
	}
	saved := t
	t.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP |
		syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	t.Lflag &^= syscall.ECHO | syscall.ICANON | syscall.IEXTEN | syscall.ISIG
	t.Cflag &^= syscall.CSIZE | syscall.PARENB
	t.Cflag |= syscall.CS8
	t.Cc[syscall.VMIN] = 1
	t.Cc[syscall.VTIME] = 0
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TCSETS, uintptr(unsafe.Pointer(&t))); errno != 0 {
		return nil, errno
	}
	return func() {
		syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TCSETS, uintptr(unsafe.Pointer(&saved)))
	}, nil
}

// readLineFallback reads a plain, line-buffered line (used when the terminal
// cannot be put into raw mode).
func readLineFallback(f *os.File, out io.Writer, prompt string) (string, error) {
	fmt.Fprint(out, prompt)
	b := bufio.NewScanner(f)
	if !b.Scan() {
		return "", io.EOF
	}
	return b.Text(), b.Err()
}
