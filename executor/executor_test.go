package executor

import (
	"os"
	"reflect"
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

// TestRun plays a short session through Executor.Run: the player steps east
// into the cellar and back west into the kitchen, then issues a command with an
// unknown subject and an unknown verb, and finally "exit". It checks the exact
// output lines the loop produces.
func TestRun(t *testing.T) {
	st := loadGame(t)

	commands := []string{
		"идти восток",
		"идти запад",
		"идти подвал", // no object named "подвал"
		"прыгать",     // no verb named "прыгать"
		"exit",
	}
	i := 0
	in := func() (string, bool) {
		if i >= len(commands) {
			return "", false
		}
		l := commands[i]
		i++
		return l, true
	}

	var outputs []string
	Run(st, in, func(text string) { outputs = append(outputs, text) })

	want := []string{
		"Погреб кухни\nЗдесь сыро и прохладно.\nВыходы: запад",
		"Кухня\nУютная кухня, отделанная деревом. У стены разведённый камин, а посередине кухни — дубовый стол.\nВыходы: восток",
		"there's no подвал here",
		"unknown verb: прыгать",
	}
	if !reflect.DeepEqual(outputs, want) {
		t.Fatalf("outputs:\n  got  %q\n  want %q", outputs, want)
	}
}

// TestStepUnknownVerb checks a single command that matches no verb.
func TestStepUnknownVerb(t *testing.T) {
	st := loadGame(t)
	res := Step(st, "полететь")
	if res.Text != "unknown verb: полететь" {
		t.Fatalf("Text = %q, want %q", res.Text, "unknown verb: полететь")
	}
	if res.Exit {
		t.Fatal("unknown verb must not stop the loop")
	}
}

// TestStepExit checks that the "exit" command stops the loop without producing
// output.
func TestStepExit(t *testing.T) {
	st := loadGame(t)
	res := Step(st, "exit")
	if !res.Exit {
		t.Fatalf("expected Exit=true, got %+v", res)
	}
	if res.Text != "" {
		t.Fatalf("exit must produce no text, got %q", res.Text)
	}
}

// TestStepEmptyLine checks that a blank line does nothing.
func TestStepEmptyLine(t *testing.T) {
	st := loadGame(t)
	res := Step(st, "   ")
	if res.Text != "" || res.Exit {
		t.Fatalf("blank line should be a no-op, got %+v", res)
	}
}

// TestRunEndOfInput checks that Run stops when the input func reports end of
// input without an explicit "exit".
func TestRunEndOfInput(t *testing.T) {
	st := loadGame(t)
	var outputs []string
	Run(st, func() (string, bool) { return "", false }, func(text string) { outputs = append(outputs, text) })
	if len(outputs) != 0 {
		t.Fatalf("expected no outputs, got %v", outputs)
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

// TestStepRequiresPlayer checks that a state without __player is reported as
// such by Step (as a user-facing message) rather than being processed.
func TestStepRequiresPlayer(t *testing.T) {
	st := model.NewState()
	res := Step(st, "идти восток")
	if !strings.Contains(res.Text, "__player") {
		t.Fatalf("Text = %q, want it to mention __player", res.Text)
	}
}

// TestRunRequiresPlayer checks that Run reports an invalid player state to the
// output handler and stops without reading any input.
func TestRunRequiresPlayer(t *testing.T) {
	st := model.NewState()
	called := false
	var messages []string
	in := func() (string, bool) { called = true; return "exit", true }
	Run(st, in, func(text string) { messages = append(messages, text) })
	if called {
		t.Fatal("Run must not read input when the state is not playable")
	}
	if len(messages) != 1 || !strings.Contains(messages[0], "__player") {
		t.Fatalf("expected one __player diagnostic, got %v", messages)
	}
}
