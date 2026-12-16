package model_test

import (
	"errors"
	"testing"

	"github.com/gremour/grife/model"
)

// fakePosErr is a minimal PositionedError for tests, standing in for the
// interpreter's runtime error type (which lives in another package).
type fakePosErr struct {
	pos  model.Pos
	head string
}

func (e *fakePosErr) Position() model.Pos { return e.pos }
func (e *fakePosErr) Header() string      { return e.head }
func (e *fakePosErr) Error() string       { return e.head }

func TestRenderErrorRuntimeStyle(t *testing.T) {
	st := &model.State{
		Sources: map[string][]string{
			"stdru.grife": []string{
				"named:",
				".rn: case => {",
				"  res.append(part.fixed_case ? part.name : part[cased_name])",
			},
		},
	}
	err := &fakePosErr{
		pos:  model.Pos{File: "stdru.grife", Line: 3, Col: 16},
		head: "describe_inv -> named.rn: cannot read field of a string",
	}

	got := model.RenderError(err, st)

	// The rendered block opens with the header (trace + cause, no position),
	// then the arrow line, the source line, and a caret under `part.fixed_case`.
	wantFrags := []string{
		"describe_inv -> named.rn: cannot read field of a string",
		"--> stdru.grife:3:16",
		"res.append(part.fixed_case ? part.name : part[cased_name])",
		"          ^^^^^",
	}
	for _, f := range wantFrags {
		if !contains(got, f) {
			t.Errorf("RenderError output missing %q\n--- got ---\n%s", f, got)
		}
	}
}

func TestRenderErrorFallsBackToFlat(t *testing.T) {
	// Without a position (or without retained sources) the renderer must return
	// the plain one-line message unchanged.
	st := &model.State{Sources: map[string][]string{"x.grife": {"line1"}}}

	if got := model.RenderError(errors.New("plain error"), st); got != "plain error" {
		t.Errorf("non-positioned error: got %q, want it unchanged", got)
	}

	// Armed with a position but not the source line → fall back too.
	pe := &fakePosErr{pos: model.Pos{File: "nope.grife", Line: 9, Col: 2}, head: "h"}
	if got := model.RenderError(pe, st); got != "h" {
		t.Errorf("out-of-line error: got %q, want flat", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
