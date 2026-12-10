package executor

import (
	"os"
	"strings"
	"testing"

	"github.com/gremour/grife/model"
	"github.com/gremour/grife/parser"
)

// loadGame builds a State from the Russian stdlib and the sample game, the same
// way the player would for the kitchen↔cellar scenario.
func loadGame(t *testing.T) *model.State {
	t.Helper()
	p := parser.New()
	for _, f := range []struct{ name, path string }{
		{"stdlib", "../stdlib/stdru.grife"},
		{"game", "../examples/testgame.grife"},
	} {
		data, err := os.ReadFile(f.path)
		if err != nil {
			t.Fatalf("read %s: %v", f.path, err)
		}
		if err := p.AddFile(f.name, data); err != nil {
			t.Fatalf("parse %s: %v", f.path, err)
		}
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("finalize: %v", err)
	}
	return st
}

// TestStepSuccess runs a couple of valid commands through Step and checks the
// reported text (the verb result) on stdout, with no Err and no Exit.
func TestStepSuccess(t *testing.T) {
	st := loadGame(t)

	res := Step(st, "идти восток")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if res.Exit {
		t.Fatal("a normal command must not stop the loop")
	}
	want := "<b>Погреб кухни</b>\nЗдесь сыро и прохладно.\n<i>Выходы: запад</i>"
	if res.Text != want {
		t.Fatalf("Text = %q, want %q", res.Text, want)
	}
}

// TestStepUnknownVerb checks a single command that matches no verb.
func TestStepUnknownVerb(t *testing.T) {
	st := loadGame(t)
	res := Step(st, "полететь")
	if res.Err == nil {
		t.Fatalf("expected an Err, got %+v", res)
	}
	if !strings.Contains(res.Err.Error(), "unknown verb") {
		t.Fatalf("Err = %q, want it to mention 'unknown verb'", res.Err)
	}
	if res.Text != "" {
		t.Fatalf("an error must leave Text empty, got %q", res.Text)
	}
	if res.Exit {
		t.Fatal("unknown verb must not stop the loop")
	}
}

// TestStepUnknownSubject checks a command whose verb exists but whose subject
// names no object.
func TestStepUnknownSubject(t *testing.T) {
	st := loadGame(t)
	res := Step(st, "идти подвал")
	if res.Err == nil {
		t.Fatalf("expected an Err, got %+v", res)
	}
	if !strings.Contains(res.Err.Error(), "no подвал here") {
		t.Fatalf("Err = %q, want it to mention the missing subject", res.Err)
	}
	if res.Exit {
		t.Fatal("unknown subject must not stop the loop")
	}
}

// TestStepExit checks that the "exit" command stops the loop without producing
// output or an error.
func TestStepExit(t *testing.T) {
	st := loadGame(t)
	res := Step(st, "exit")
	if !res.Exit {
		t.Fatalf("expected Exit=true, got %+v", res)
	}
	if res.Text != "" || res.Err != nil {
		t.Fatalf("exit must produce no text/err, got %+v", res)
	}
}

// TestStepStringDo checks that a verb whose `.do` is a plain string (not a
// function) returns that string verbatim as the response. (Loads via the stdlib
// normally, but a self-contained state is enough and immune to other stdlib
// parsing issues.)
func TestStepStringDo(t *testing.T) {
	st := model.NewState()
	verbProto := model.NewObject("__verb", nil)
	st.Add(verbProto)
	helper := model.NewObject("__helper", []string{"__verb"})
	helper.Fields["name"] = model.NewString("справка")
	helper.Fields["do"] = model.NewString("Вот подсказка.\nВторая строка.")
	st.Add(helper)
	player := model.NewObject("__player", nil)
	player.Fields["location"] = model.NewRef("__player")
	st.Add(player) // player is __player itself; its location references itself

	res := Step(st, "справка")
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if res.Exit {
		t.Fatal("a normal command must not stop the loop")
	}
	if res.Text != "Вот подсказка.\nВторая строка." {
		t.Fatalf("Text = %q, want the verb's string 'do' verbatim", res.Text)
	}
}

// TestStepEmptyLine checks that a blank line is a no-op.
func TestStepEmptyLine(t *testing.T) {
	st := loadGame(t)
	res := Step(st, "   ")
	if res.Text != "" || res.Exit || res.Err != nil {
		t.Fatalf("blank line should be a no-op, got %+v", res)
	}
}

// TestStepRequiresPlayer checks that a state without __player is reported as an
// error rather than being processed.
func TestStepRequiresPlayer(t *testing.T) {
	st := model.NewState()
	res := Step(st, "идти восток")
	if res.Err == nil {
		t.Fatalf("expected an Err, got %+v", res)
	}
	if !strings.Contains(res.Err.Error(), "__player") {
		t.Fatalf("Err = %q, want it to mention __player", res.Err)
	}
}

// TestValidate checks the executor's contract on the state: a playable state
// must define __player whose location is not none but a reference to an existing
// object.
func TestValidate(t *testing.T) {
	kitchen := model.NewObject("kitchen", nil)
	newState := func() *model.State { return model.NewState() }
	withPlayer := func(st *model.State, loc *model.Value) *model.State {
		st.Add(kitchen)
		p := model.NewObject("__player", nil)
		p.Fields["location"] = loc
		st.Add(p)
		return st
	}

	cases := []struct {
		name    string
		build   func() *model.State
		wantErr bool
	}{
		{"missing player", func() *model.State {
			return newState()
		}, true},
		{"player without location", func() *model.State {
			st := newState()
			st.Add(kitchen)
			st.Add(model.NewObject("__player", nil))
			return st
		}, true},
		{"location none", func() *model.State {
			return withPlayer(newState(), model.NewValueNone())
		}, true},
		{"location is a string, not a ref", func() *model.State {
			return withPlayer(newState(), model.NewString("kitchen"))
		}, true},
		{"location refs unknown object", func() *model.State {
			return withPlayer(newState(), model.NewRef("nope"))
		}, true},
		{"valid", func() *model.State {
			return withPlayer(newState(), model.NewRef("kitchen"))
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Validate(tc.build())
			if tc.wantErr && err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
