package parser

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gremour/grife/model"
)

// Pos is the source position type used throughout the parser — both the
// declarative layer and the code layer. It is an alias of model.Pos so that
// parse diagnostics and AST nodes carry the identical type (and to avoid
// importing anything extra at the use sites).
type Pos = model.Pos

// parseErrorf builds a ParseError at the given position. msg must be a format
// string and its arguments.
func parseErrorf(pos Pos, format string, args ...any) *ParseError {
	return &ParseError{
		Pos: pos,
		Msg: fmt.Sprintf(format, args...),
	}
}

// ParseError is an error produced while parsing a grife file — in either the
// declarative (data) layer or the code layer (snippet / `=>` body AST
// construction). Both are static errors that occur while the state is being
// built, and both report a source position, so they share one type. It carries
// the position so the error can be rendered Rust-style, pointing at the
// offending token.
type ParseError struct {
	Pos Pos
	Msg string
}

// Error returns a compact one-line form `file:line:col: msg`. The full
// Rust-style render with the source excerpt is produced by RenderError, which
// has access to the offending source line.
func (e *ParseError) Error() string {
	loc := fmt.Sprintf("%s:%d", e.Pos.File, e.Pos.Line)
	if e.Pos.Col > 0 {
		loc += fmt.Sprintf(":%d", e.Pos.Col)
	}
	return loc + ": " + e.Msg
}

// Unwrap supports errors.As / errors.Is so callers can detect a ParseError.
func (e *ParseError) Unwrap() error { return nil }

// renderError produces the Rust-style diagnostic for err if it is a *ParseError,
// given the full source line it refers to; for any other error it falls back to
// err.Error(). The caret run spans from the reported column to the end of the
// line, which is enough to point at the offending token.
func renderError(err error, line string) string {
	var pe *ParseError
	if errors.As(err, &pe) {
		gutter := fmt.Sprintf("%d", pe.Pos.Line)
		margin := len(gutter) + 1 // room for the ` | ` separator plus one space

		var sb strings.Builder
		fmt.Fprintf(&sb, "error: %s\n", pe.Msg)
		if pe.Pos.Col > 0 {
			fmt.Fprintf(&sb, "%s--> %s:%d:%d\n", strings.Repeat(" ", margin), pe.Pos.File, pe.Pos.Line, pe.Pos.Col)
		} else {
			fmt.Fprintf(&sb, "%s--> %s:%d\n", strings.Repeat(" ", margin), pe.Pos.File, pe.Pos.Line)
		}
		fmt.Fprintf(&sb, "%s | %s\n", gutter, line)

		// Caret line: spaces to the column, then a run of '^'. The leading
		// repeat uses margin so the '|' colon lines up with the gutter line's.
		caretLen := 0
		if pe.Pos.Col > 0 {
			caretLen = len(line) - (pe.Pos.Col - 1)
			if caretLen < 1 {
				caretLen = 1
			}
		}
		// Guard Col < 1 up front: a negative repeat count would panic.
		indent := ""
		if pe.Pos.Col > 0 {
			indent = strings.Repeat(" ", pe.Pos.Col-1)
		}
		fmt.Fprintf(&sb, "%s| %s%s\n", strings.Repeat(" ", margin), indent, strings.Repeat("^", caretLen))
		return sb.String()
	}
	return err.Error()
}
