// Command congrife is the grife console player.
//
// It takes a release grife game file (a `.grifegm`, as produced by `grifec`),
// validates it, shows the game's startup text (executor.Start), and runs the
// game loop: each input line is passed verbatim to the executor, whose result
// is routed back — normal output to stdout, a "> " prompt before each command,
// debug() lines (with -v) colored and prefixed "[DEBUG]\u00a0" on stdout, and
// command/runtime errors to stderr. On an interactive terminal the prompt is
// line-edited in raw mode: the last N commands are remembered (default 100) and
// the up/down arrow keys recall them. With --scribe, the session (commands,
// output, errors) is also recorded to a plain-text file with no ANSI colors.
// The loop lives here, in the player, not in the executor library.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/gremour/grife/executor"
	"github.com/gremour/grife/model"
	"github.com/gremour/grife/serializer"
)

// ANSI escape sequences used for console coloring. We emit them only onto a real
// terminal (see isTerminal); piped output stays plain, and tests keep ANSI-free
// text.
const (
	ansiBrown  = "\x1b[33m" // debug() lines: brown/dark-yellow
	ansiBold   = "\x1b[93m" // <b>...</b> room title: bright yellow (not brown like debug)
	ansiItalic = "\x1b[96m" // <i>...</i> exits list: голубой / bright cyan
	ansiPrompt = "\x1b[90m" // "> " prompt: dark gray
	ansiReset  = "\x1b[0m"
)

func main() {
	verbose := flag.Bool("v", false, "print debug() output to stdout")
	transcript := flag.String("scribe", "", "write a plain-text transcript of this session to the file")
	flag.Usage = usage
	flag.Parse()

	if flag.NArg() != 1 {
		usage()
		os.Exit(2)
	}

	data, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		fail("read %s: %v", flag.Arg(0), err)
	}

	st, err := serializer.Unmarshal(data)
	if err != nil {
		fail("decode %s: %v", flag.Arg(0), err)
	}

	if err := executor.Validate(st); err != nil {
		fail("invalid game: %v", err)
	}

	scr, err := openScribe(*transcript)
	if err != nil {
		fail("open transcript: %v", err)
	}
	defer scr.close()

	// On Windows (Win10+ consoles) ANSI colors need VT processing switched on;
	// on Unix this is a no-op. Detection follows, while we still run against
	// the real os.Stdout.
	enableVT()
	color := isTerminal(os.Stdout)

	if err := play(st, os.Stdin, os.Stdout, os.Stderr, scr, *verbose, color); err != nil {
		fail("%v", err)
	}
}

// play shows the game's startup text and then runs the game loop against st,
// reading command lines from in. Each command's result is routed to out
// (stdout) and errors to errOut (stderr). With verbose, debug() lines are
// written to out prefixed "[DEBUG] " and — when color is set — in brown. A "> "
// prompt is written to out before each command. When scr is non-nil the whole
// session (commands, output, errors) is also recorded there in plain text with
// no ANSI colors. play returns when "exit" is read or the input is exhausted.
func play(st *model.State, in io.Reader, out, errOut io.Writer, scr *scribe, verbose, color bool) error {
	debug := func(line string) {
		if !verbose {
			return
		}
		if color {
			fmt.Fprintln(out, ansiBrown+"[DEBUG] "+line+ansiReset)
		} else {
			fmt.Fprintln(out, "[DEBUG] "+line)
		}
		if scr != nil {
			scr.line("[DEBUG] " + line)
		}
	}
	emit := func(res *executor.Result) {
		for _, d := range res.Debug {
			debug(d)
		}
		if res.Text != "" {
			fmt.Fprintln(out, renderText(res.Text, color))
			if scr != nil {
				scr.line(res.Text) // raw result: markup kept, colors not added
			}
		}
		if res.Err != nil {
			fmt.Fprintln(errOut, res.Err)
			if scr != nil {
				scr.line(res.Err.Error())
			}
		}
	}

	// Startup: the game's welcome (__intro) and starting-location description
	// (__look), both optional.
	emit(executor.Start(st))

	// Keep the player's recent commands so the up/down arrows can recall them
	// during the session.
	hist := newHistory(defaultHistoryLimit)
	interactive, inputFile := terminalInput(in)

	var sc *bufio.Scanner
	if !interactive {
		sc = bufio.NewScanner(in)
	}

	prompt := "> "
	if color {
		prompt = ansiPrompt + prompt + ansiReset
	}

	for {
		var line string
		if interactive {
			// Raw-mode editor with arrow-key history navigation.
			l, err := readLineTerm(inputFile, out, hist, prompt)
			if err != nil {
				return nil // EOF (Ctrl-D) or an I/O error ends the session
			}
			line = l
		} else {
			// Piped/file input: plain line-buffered reading with no editing.
			fmt.Fprint(out, "> ")
			if !sc.Scan() {
				break
			}
			fmt.Fprint(out, "\n")
			line = sc.Text()
		}

		// A line whose first non-whitespace character is ">" is a reviewer
		// comment: it is never sent to the executor (and never run), but is
		// recorded verbatim in the transcript when --scribe is enabled.
		if isComment(line) {
			if scr != nil {
				scr.line(line)
			}
			continue
		}

		if scr != nil && strings.TrimSpace(line) != "" {
			scr.command(line)
		}
		hist.add(line)
		res := executor.Step(st, line)
		emit(res)
		if res.Exit {
			return nil
		}
	}
	if sc != nil {
		if err := sc.Err(); err != nil {
			return err
		}
	}
	return nil
}

// isTerminal reports whether w is an interactive character device (a real
// terminal) as opposed to a pipe or file. Colors are only safe on the former.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// terminalInput reports whether in is an interactive terminal (a device a
// readline editor can drive in raw mode) and, if so, returns the underlying
// *os.File to read from.
func terminalInput(in io.Reader) (bool, *os.File) {
	f, ok := in.(*os.File)
	if !ok {
		return false, nil
	}
	fi, err := f.Stat()
	if err != nil {
		return false, nil
	}
	if fi.Mode()&os.ModeCharDevice == 0 {
		return false, nil
	}
	return true, f
}

// isComment reports whether a line is a reviewer comment — its first
// non-whitespace character is ">". Such lines are not commands.
func isComment(line string) bool {
	trim := strings.TrimLeft(line, " \t")
	return strings.HasPrefix(trim, ">")
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "congrife: "+format+"\n", args...)
	os.Exit(1)
}

func usage() {
	fmt.Fprint(os.Stderr, `usage: congrife [-v] <game.grifegm>

Loads a release grife game (a .grifegm file, as produced by grifec),
validates it, and runs the interactive loop. The verb is the first word of each
line; the remaining words are its arguments. "exit" ends the session. Normal
output goes to stdout; command and runtime errors go to stderr; with -v,
debug() output is printed to stdout, prefixed [DEBUG], in brown/dark-yellow.
On a terminal, the up/down arrow keys recall the last 100 commands typed during
the session. With --scribe FILE the whole session is written to FILE as plain
text (no colors); a line whose first non-space character is ">" is a reviewer
comment: it is not sent to the executor and is written to FILE verbatim.
`)
}
