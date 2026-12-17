package parser

import (
	"errors"
	"fmt"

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

// parseTokErrorf builds a ParseError pointing at a whole token: the position of
// its first byte plus its byte width, so the rendered caret underlines exactly
// the offending token (the code-layer columns are byte-based, so a token's
// span is its byte length in the source).
func parseTokErrorf(pos Pos, tok string, format string, args ...any) *ParseError {
	return &ParseError{
		Pos: Pos{File: pos.File, Line: pos.Line, Col: pos.Col, Len: len(tok)},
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
// line, which is enough to point at the offending token. The location-and-caret
// block is shared with the player's runtime diagnostics (model.RenderSourceBlock)
// so parse and runtime errors render identically.
func renderError(err error, line string) string {
	var pe *ParseError
	if errors.As(err, &pe) {
		return "error: " + pe.Msg + "\n" + model.RenderSourceBlock(pe.Pos, line)
	}
	return err.Error()
}
