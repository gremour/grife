package model

import (
	"errors"
	"fmt"
	"strings"
)

// PositionedError is implemented by a runtime error that can point at the
// source line that caused it. The interpreter's runtime error type satisfies
// it; defining it here (rather than importing the interpreter package) lets the
// player render any error Rust-style without a dependency on the evaluator.
//
//   - Position returns the offending source position (zero when unknown).
//   - Header returns the one-line message for the top of a diagnostic: the
//     owner-path trace plus the bare cause, without the position — the position
//     is shown on the arrow line of the rendered block instead.
type PositionedError interface {
	Position() Pos
	Header() string
}

// RenderSourceBlock formats the "arrow location + source line + caret" part of a
// Rust-style diagnostic for a position and its source line. It is shared by the
// parser (parse errors) and the player (runtime errors) so both render the same
// shape:
//
//	  --> file:line:col
//	<gutter> | <line>
//	     | <spaces><caret>
//
// The caret run starts at the reported column and extends to the end of the
// line (or, when Pos.Len is set, exactly across that byte-wide span, clamping
// to the line's end). It returns a trailing newline. If the line is empty the
// caller should not call this (no useful excerpt can be drawn).
func RenderSourceBlock(pos Pos, line string) string {
	gutter := fmt.Sprintf("%d", pos.Line)
	margin := len(gutter) + 1 // room for the ` | ` separator plus one space

	var sb strings.Builder
	if pos.Col > 0 {
		fmt.Fprintf(&sb, "%s--> %s:%d:%d\n", strings.Repeat(" ", margin), pos.File, pos.Line, pos.Col)
	} else {
		fmt.Fprintf(&sb, "%s--> %s:%d\n", strings.Repeat(" ", margin), pos.File, pos.Line)
	}
	fmt.Fprintf(&sb, "%s | %s\n", gutter, line)

	// Caret line: spaces to the column, then a run of '^'. The leading repeat
	// uses margin so the '|' colon lines up with the gutter line's. When the
	// contributor recorded a token span (Pos.Len > 0) the caret covers exactly
	// that span; otherwise it runs to the end of the line.
	if pos.Col > 0 {
		indent := strings.Repeat(" ", pos.Col-1)
		caretLen := len(line) - pos.Col + 1
		if pos.Len > 0 {
			caretLen = pos.Len
		}
		if caretLen < 1 {
			caretLen = 1
		}
		if available := len(line) - pos.Col + 1; caretLen > available {
			caretLen = available
		}
		if caretLen < 1 {
			caretLen = 1
		}
		fmt.Fprintf(&sb, "%s| %s%s\n", strings.Repeat(" ", margin), indent, strings.Repeat("^", caretLen))
	} else {
		fmt.Fprintf(&sb, "%s|\n", strings.Repeat(" ", margin))
	}
	return sb.String()
}

// RenderError renders a runtime error Rust-style when it carries a position and
// the state still holds the source line for it; otherwise it falls back to the
// plain one-line err.Error(). The result starts with the error's header line and
// is followed by the source excerpt with a caret pointing at the failing code:
//
//	describe_inv -> rn: cannot read field of a string
//	  --> stdlib/stdru.grife:403:11
//	403 |           res.append(part.fixed_case ? part.name : part[cased_name])
//	    |                 ^^^^^
func RenderError(err error, st *State) string {
	var pe PositionedError
	if !errors.As(err, &pe) {
		return err.Error()
	}
	pos := pe.Position()
	if pos.File == "" || pos.Line < 1 || pos.Col < 1 {
		return err.Error()
	}
	if st != nil && st.Sources != nil {
		if lines, ok := st.Sources[pos.File]; ok && pos.Line <= len(lines) {
			line := lines[pos.Line-1]
			return pe.Header() + "\n" + RenderSourceBlock(pos, line)
		}
	}
	return err.Error()
}
